package cas

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Youwenqwq/ysu-go/internal/htmlx"
	"github.com/Youwenqwq/ysu-go/internal/httpx"
)

var (
	ticketRe     = regexp.MustCompile(`ticket=(ST-[^&\s]+)`)
	metaRedirRe  = regexp.MustCompile(`(?i)content="0;\s*url=([^"]+)"`)
	wxQRCodeRe   = regexp.MustCompile(`/connect/qrcode/([a-zA-Z0-9]+)`)
	wxErrcodeRe  = regexp.MustCompile(`window\.wx_errcode=(\d+)`)
	wxCodeRe     = regexp.MustCompile(`window\.wx_code='([^']*)'`)
)

const loginPageCacheTTL = 60 * time.Second

// Client is the YSU CAS unified authentication gateway client.
type Client struct {
	http *httpx.Client

	cacheMu        sync.Mutex
	loginPageHTML  string
	loginPageURL   string
	loginPageReady time.Time
}

// NewClient creates a CAS client, optionally applying an existing Credential and httpx options.
func NewClient(cred *Credential, opts ...httpx.Option) *Client {
	c := &Client{
		http: httpx.NewClient(opts...),
	}
	if cred != nil {
		cred.Apply(c.http.Jar)
	}
	return c
}

// HTTPClient returns the underlying httpx.Client (used internally by service clients or custom options).
func (c *Client) HTTPClient() *httpx.Client {
	return c.http
}

// Credential extracts the current CAS credential snapshot from the session jar.
func (c *Client) Credential() Credential {
	return CredentialFromJar(c.http.Jar)
}

// RestoreCredential installs cred into the CAS client's cookie jar.
func (c *Client) RestoreCredential(cred Credential) {
	c.invalidateLoginCache()
	cred.Apply(c.http.Jar)
}

func (c *Client) invalidateLoginCache() {
	c.cacheMu.Lock()
	c.loginPageHTML = ""
	c.loginPageURL = ""
	c.loginPageReady = time.Time{}
	c.cacheMu.Unlock()
}

// IsReauthPage checks if HTML content looks like a CAS secondary authentication page.
func IsReauthPage(htmlStr string) bool {
	return strings.Contains(htmlStr, "reAuthCheck") ||
		strings.Contains(htmlStr, "Multifactor") ||
		strings.Contains(htmlStr, "reAuthType") ||
		strings.Contains(htmlStr, "二次认证")
}

// IsIPFrozen checks if HTML content indicates CAS IP freeze/rate-limit block.
func IsIPFrozen(htmlStr string) bool {
	return strings.Contains(htmlStr, "IP freeze") ||
		strings.Contains(htmlStr, "has been blocked") ||
		strings.Contains(htmlStr, "IP被冻结")
}

func isRedirectStatus(code int) bool {
	return code == 301 || code == 302 || code == 303 || code == 307 || code == 308
}

func isReauthLocation(rawURL string) bool {
	return strings.Contains(rawURL, "reAuthCheck") || strings.Contains(rawURL, "isMultifactor")
}

func isUnauthenticatedLocation(rawURL string) bool {
	base, _ := url.Parse(AuthLoginURL)
	u, err := url.Parse(rawURL)
	if err != nil {
		return isReauthLocation(rawURL)
	}
	resolved := base.ResolveReference(u)
	return strings.Contains(resolved.Path, "/authserver/login") || isReauthLocation(rawURL)
}

// InspectAuthStatus checks fine-grained CAS authentication state, distinguishing
// unauthenticated sessions from sessions stuck on MFA.
func (c *Client) InspectAuthStatus(ctx context.Context) (AuthStatus, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, AuthIndexURL, nil)
	if err != nil {
		return AuthStatus{}, err
	}
	resp, err := c.http.DoNoRedirect(req)
	if err != nil {
		return AuthStatus{}, fmt.Errorf("cas gateway unreachable: %w", err)
	}
	bodyBytes, _ := httpx.ReadBody(resp)
	body := string(bodyBytes)

	if isRedirectStatus(resp.StatusCode) {
		loc := resp.Header.Get("Location")
		if loc == "" {
			return AuthStatus{}, newError(ErrProtocol, "CAS status redirect missing Location")
		}
		if isReauthLocation(loc) {
			return AuthStatus{Authenticated: false, NeedsMFA: true}, nil
		}
		if isUnauthenticatedLocation(loc) {
			return AuthStatus{Authenticated: false, NeedsMFA: false}, nil
		}
		return AuthStatus{Authenticated: true, NeedsMFA: false}, nil
	}

	if resp.StatusCode == http.StatusOK {
		if IsIPFrozen(body) {
			return AuthStatus{}, newError(ErrIPBlocked, "IP 被认证网关冻结，请稍后再试或联系管理员")
		}
		finalURL := ""
		if resp.Request != nil && resp.Request.URL != nil {
			finalURL = resp.Request.URL.String()
		}
		if isReauthLocation(finalURL) {
			return AuthStatus{Authenticated: false, NeedsMFA: true}, nil
		}
		if finalURL != "" && isUnauthenticatedLocation(finalURL) {
			return AuthStatus{Authenticated: false, NeedsMFA: false}, nil
		}
		if IsReauthPage(body) {
			return AuthStatus{Authenticated: false, NeedsMFA: true}, nil
		}
		return AuthStatus{Authenticated: true, NeedsMFA: false}, nil
	}

	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return AuthStatus{Authenticated: false, NeedsMFA: false}, nil
	}

	return AuthStatus{}, newError(ErrProtocol, "CAS status request returned HTTP %d", resp.StatusCode)
}

// IsAuthenticated reports whether the current session holds a valid TGC.
func (c *Client) IsAuthenticated(ctx context.Context) (bool, error) {
	st, err := c.InspectAuthStatus(ctx)
	if err != nil {
		return false, err
	}
	return st.Authenticated, nil
}

// EnsureMFAFingerprint registers a browser device fingerprint cookie when no CASTGC
// is present, allowing trusted sessions to bypass secondary MFA.
func (c *Client) EnsureMFAFingerprint(ctx context.Context, fingerprint string) string {
	for _, ck := range c.http.Jar.All() {
		if ck.Name == MfaFingerprintCookie && ck.Value != "" {
			return ck.Value
		}
	}
	for _, ck := range c.http.Jar.All() {
		if ck.Name == "CASTGC" && ck.Value != "" {
			return ""
		}
	}

	bfp := fingerprint
	if bfp == "" {
		var buf [16]byte
		if _, err := rand.Read(buf[:]); err == nil {
			bfp = hex.EncodeToString(buf[:])
		} else {
			bfp = strconv.FormatInt(time.Now().UnixNano(), 16)
		}
	}

	u := fmt.Sprintf("%s?bfp=%s&_=%d", BfpInfoURL, url.QueryEscape(bfp), time.Now().UnixMilli())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err == nil {
		if resp, err := c.http.DoNoRedirect(req); err == nil {
			_, _ = httpx.ReadBody(resp)
		}
	}

	for _, ck := range c.http.Jar.All() {
		if ck.Name == MfaFingerprintCookie && ck.Value != "" {
			return ck.Value
		}
	}
	return ""
}

// PrepareLogin warms up the login flow by registering MFA fingerprint and caching the login page.
func (c *Client) PrepareLogin(ctx context.Context, forceRefresh bool) error {
	c.EnsureMFAFingerprint(ctx, "")
	_, _, err := c.getLoginPage(ctx, forceRefresh)
	return err
}

// Logout logs out of CAS and clears local CASTGC cookies.
func (c *Client) Logout(ctx context.Context) {
	hasTGC := false
	for _, ck := range c.http.Jar.All() {
		if ck.Name == "CASTGC" && ck.Value != "" {
			hasTGC = true
			break
		}
	}
	if hasTGC {
		if req, err := http.NewRequestWithContext(ctx, http.MethodGet, AuthLogoutURL, nil); err == nil {
			if resp, err := c.http.Do(req); err == nil {
				_, _ = httpx.ReadBody(resp)
			}
		}
	}
	c.invalidateLoginCache()
	c.http.Jar.ClearName("CASTGC")
}

// FetchCaptcha checks if captcha is required for username and fetches the PNG bytes if so.
func (c *Client) FetchCaptcha(ctx context.Context, username string) (*CaptchaChallenge, error) {
	u := fmt.Sprintf("%s?username=%s", CheckCaptchaURL, url.QueryEscape(username))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, nil
	}
	body, err := httpx.ReadBody(resp)
	if err != nil {
		return nil, nil
	}
	var payload struct {
		IsNeed bool `json:"isNeed"`
	}
	if err := json.Unmarshal(body, &payload); err != nil || !payload.IsNeed {
		return nil, nil
	}

	imgURL := fmt.Sprintf("%s?_=%d", GetCaptchaURL, time.Now().UnixMilli())
	imgReq, err := http.NewRequestWithContext(ctx, http.MethodGet, imgURL, nil)
	if err != nil {
		return nil, err
	}
	imgResp, err := c.http.Do(imgReq)
	if err != nil {
		return nil, err
	}
	imgBytes, err := httpx.ReadBody(imgResp)
	if err != nil {
		return nil, err
	}
	if imgResp.StatusCode >= 400 {
		return nil, newError(ErrProtocol, "getCaptcha returned HTTP %d", imgResp.StatusCode)
	}
	return &CaptchaChallenge{ImagePNG: imgBytes}, nil
}

func (c *Client) getLoginPage(ctx context.Context, forceRefresh bool) (string, string, error) {
	c.cacheMu.Lock()
	if !forceRefresh && c.loginPageHTML != "" && time.Since(c.loginPageReady) < loginPageCacheTTL {
		htmlStr, finalURL := c.loginPageHTML, c.loginPageURL
		c.cacheMu.Unlock()
		return htmlStr, finalURL, nil
	}
	c.cacheMu.Unlock()

	c.EnsureMFAFingerprint(ctx, "")
	targetURL := fmt.Sprintf("%s?service=%s", AuthLoginURL, url.QueryEscape(DefaultLoginService))

	fetchOnce := func() (string, string, int, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
		if err != nil {
			return "", "", 0, err
		}
		resp, err := c.http.Do(req)
		if err != nil {
			return "", "", 0, err
		}
		b, err := httpx.ReadBody(resp)
		if err != nil {
			return "", "", resp.StatusCode, err
		}
		final := targetURL
		if resp.Request != nil && resp.Request.URL != nil {
			final = resp.Request.URL.String()
		}
		return string(b), final, resp.StatusCode, nil
	}

	htmlStr, finalURL, status, err := fetchOnce()
	if err != nil {
		return "", "", err
	}

	if strings.Contains(finalURL, "/authserver/login") {
		hasTGC := false
		for _, ck := range c.http.Jar.All() {
			if ck.Name == "CASTGC" {
				hasTGC = true
				break
			}
		}
		if hasTGC {
			c.http.Jar.ClearName("CASTGC")
			htmlStr, finalURL, status, err = fetchOnce()
			if err != nil {
				return "", "", err
			}
		}
	}

	if status >= 400 {
		return "", "", newError(ErrProtocol, "login page returned HTTP %d", status)
	}

	c.cacheMu.Lock()
	c.loginPageHTML = htmlStr
	c.loginPageURL = finalURL
	c.loginPageReady = time.Now()
	c.cacheMu.Unlock()

	return htmlStr, finalURL, nil
}

// LoginStep1 submits first-factor username/password credentials.
func (c *Client) LoginStep1(ctx context.Context, username, password, captcha string) (Step1Result, error) {
	htmlStr, finalURL, err := c.getLoginPage(ctx, false)
	if err != nil {
		return Step1Result{}, err
	}

	if !strings.Contains(finalURL, "/authserver/login") {
		if isReauthLocation(finalURL) || IsReauthPage(htmlStr) {
			return Step1Result{Authenticated: false, NeedsMFA: true, Username: username}, nil
		}
		verified, err := c.InspectAuthStatus(ctx)
		if err != nil {
			return Step1Result{}, err
		}
		if verified.Authenticated {
			c.invalidateLoginCache()
			return Step1Result{Authenticated: true, NeedsMFA: false, Username: username}, nil
		}
		if verified.NeedsMFA {
			return Step1Result{Authenticated: false, NeedsMFA: true, Username: username}, nil
		}
		return Step1Result{}, newError(ErrLoginFailed, "CAS session is not authenticated")
	}

	fields := htmlx.ExtractHiddenFields(htmlStr, "userNameLogin")
	execution := fields["execution"]
	salt := fields["pwdEncryptSalt"]
	if execution == "" {
		return Step1Result{}, newError(ErrProtocol, "login page missing 'execution' field")
	}
	if salt == "" {
		return Step1Result{}, newError(ErrProtocol, "login page missing 'pwdEncryptSalt' field")
	}

	encrypted, err := EncryptPassword(password, salt)
	if err != nil {
		return Step1Result{}, newError(ErrProtocol, "password encryption failed: %v", err)
	}

	form := url.Values{
		"username":   {username},
		"password":   {encrypted},
		"captcha":    {captcha},
		"_eventId":   {"submit"},
		"cllt":       {"userNameLogin"},
		"dllt":       {"generalLogin"},
		"lt":         {""},
		"execution":  {execution},
		"rememberMe": {"true"},
	}

	encodedService := url.QueryEscape(DefaultLoginService)
	loginURL := fmt.Sprintf("%s?service=%s&_=%d", AuthLoginURL, encodedService, time.Now().UnixMilli())
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, loginURL, strings.NewReader(form.Encode()))
	if err != nil {
		return Step1Result{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", CerBaseURL)
	req.Header.Set("Referer", fmt.Sprintf("%s?service=%s", AuthLoginURL, encodedService))

	resp, err := c.http.DoNoRedirect(req)
	if err != nil {
		return Step1Result{}, err
	}
	bodyBytes, err := httpx.ReadBody(resp)
	if err != nil {
		return Step1Result{}, err
	}
	res, err := c.classifyStep1Response(ctx, resp, string(bodyBytes), username)
	if err != nil {
		return Step1Result{}, err
	}
	if res.Authenticated {
		verified, err := c.InspectAuthStatus(ctx)
		if err != nil {
			return Step1Result{}, err
		}
		if !verified.Authenticated {
			if verified.NeedsMFA {
				return Step1Result{Authenticated: false, NeedsMFA: true, Username: username}, nil
			}
			return Step1Result{}, newError(ErrLoginFailed, "CAS session verification failed after login")
		}
		c.invalidateLoginCache()
	}
	return res, nil
}

func (c *Client) classifyStep1Response(ctx context.Context, resp *http.Response, body, username string) (Step1Result, error) {
	if isRedirectStatus(resp.StatusCode) {
		location := resp.Header.Get("Location")
		if isReauthLocation(location) {
			if req, err := http.NewRequestWithContext(ctx, http.MethodGet, location, nil); err == nil {
				if r, err := c.http.Do(req); err == nil {
					_, _ = httpx.ReadBody(r)
				}
			}
			return Step1Result{Authenticated: false, NeedsMFA: true, Username: username}, nil
		}
		if strings.Contains(location, DefaultLoginService) || strings.Contains(location, "ticket=") {
			if req, err := http.NewRequestWithContext(ctx, http.MethodGet, location, nil); err == nil {
				if r, err := c.http.Do(req); err == nil {
					_, _ = httpx.ReadBody(r)
				}
			}
			return Step1Result{Authenticated: true, NeedsMFA: false, Username: username}, nil
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, location, nil)
		if err != nil {
			return Step1Result{}, newError(ErrProtocol, "invalid redirect URL: %v", err)
		}
		follow, err := c.http.Do(req)
		if err != nil {
			return Step1Result{}, newError(ErrProtocol, "failed to follow redirect: %v", err)
		}
		followBodyBytes, _ := httpx.ReadBody(follow)
		followBody := string(followBodyBytes)
		followURL := ""
		if follow.Request != nil && follow.Request.URL != nil {
			followURL = follow.Request.URL.String()
		}
		if strings.Contains(followURL, DefaultLoginService) || strings.Contains(followURL, "ticket=") {
			return Step1Result{Authenticated: true, NeedsMFA: false, Username: username}, nil
		}
		if IsReauthPage(followBody) {
			return Step1Result{Authenticated: false, NeedsMFA: true, Username: username}, nil
		}
		return Step1Result{}, newError(ErrProtocol, "unrecognized redirect chain after first-factor: %s", followURL)
	}

	if resp.StatusCode == http.StatusOK {
		if IsIPFrozen(body) {
			return Step1Result{}, newError(ErrIPBlocked, "IP 被认证网关冻结，请稍后再试或联系管理员")
		}
		if IsReauthPage(body) {
			return Step1Result{Authenticated: false, NeedsMFA: true, Username: username}, nil
		}
		if errMsg := htmlx.ExtractErrorMessage(body); errMsg != "" {
			if strings.Contains(errMsg, "验证码") || strings.Contains(strings.ToLower(errMsg), "captcha") {
				return Step1Result{}, newError(ErrNeedCaptcha, "%s", errMsg)
			}
			return Step1Result{}, newError(ErrLoginFailed, "%s", errMsg)
		}
		return Step1Result{}, newError(ErrLoginFailed, "first-factor authentication failed")
	}

	return Step1Result{}, newError(ErrProtocol, "unexpected status code from CAS: %d", resp.StatusCode)
}

// RequestMFACode switches MFA type and triggers sending a one-time code.
func (c *Client) RequestMFACode(ctx context.Context, username string, method MFAMethod) (MFAChallenge, error) {
	if method == "" {
		method = MFAMethodCpdaily
	}
	typeCode, ok := mfaMethodToCode[method]
	authCodeType, ok2 := mfaMethodToAuthCodeType[method]
	if !ok || !ok2 {
		return MFAChallenge{}, newError(ErrProtocol, "unsupported MFA method: %s", method)
	}

	encodedService := url.QueryEscape(DefaultLoginService)
	referer := fmt.Sprintf("%s/authserver/reAuthCheck/reAuthLoginView.do?isMultifactor=true&service=%s", CerBaseURL, encodedService)

	typeForm := url.Values{
		"isMultifactor": {"true"},
		"reAuthType":    {typeCode},
		"service":       {DefaultLoginService},
	}
	typeReq, err := http.NewRequestWithContext(ctx, http.MethodPost, ReauthTypeURL, strings.NewReader(typeForm.Encode()))
	if err != nil {
		return MFAChallenge{}, err
	}
	typeReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	typeReq.Header.Set("Referer", referer)
	typeReq.Header.Set("X-Requested-With", "XMLHttpRequest")
	if r, err := c.http.Do(typeReq); err == nil {
		_, _ = httpx.ReadBody(r)
	}

	sendForm := url.Values{
		"userName":         {username},
		"authCodeTypeName": {authCodeType},
	}
	sendReq, err := http.NewRequestWithContext(ctx, http.MethodPost, ReauthSendCodeURL, strings.NewReader(sendForm.Encode()))
	if err != nil {
		return MFAChallenge{}, err
	}
	sendReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	sendReq.Header.Set("Referer", referer)
	sendReq.Header.Set("X-Requested-With", "XMLHttpRequest")

	resp, err := c.http.Do(sendReq)
	if err != nil {
		return MFAChallenge{}, err
	}
	body, err := httpx.ReadBody(resp)
	if err != nil {
		return MFAChallenge{}, err
	}

	var result map[string]any
	if err := json.Unmarshal(body, &result); err != nil {
		return MFAChallenge{}, newError(ErrProtocol, "reauth send-code returned non-JSON")
	}

	res, _ := result["res"].(string)
	msg, _ := result["returnMessage"].(string)
	mobile, _ := result["mobile"].(string)

	switch res {
	case "success", "cpdaily_success", "wechat_success", "other_success":
		return MFAChallenge{
			Method:     method,
			MethodCode: typeCode,
			MobileHint: mobile,
			Username:   username,
			Raw:        result,
		}, nil
	case "code_time_fail":
		return MFAChallenge{}, newError(ErrMFAFailed, "send too frequent: %s", msg)
	default:
		return MFAChallenge{}, newError(ErrProtocol, "unexpected reauth send-code response: res=%q msg=%q", res, msg)
	}
}

// SubmitMFACode submits the one-time MFA verification code.
func (c *Client) SubmitMFACode(ctx context.Context, challenge MFAChallenge, code string) (Credential, error) {
	encodedService := url.QueryEscape(DefaultLoginService)
	referer := fmt.Sprintf("%s/authserver/reAuthCheck/reAuthLoginView.do?isMultifactor=true&service=%s", CerBaseURL, encodedService)

	form := url.Values{
		"service":       {DefaultLoginService},
		"reAuthType":    {challenge.MethodCode},
		"isMultifactor": {"true"},
		"skipTmpReAuth": {"true"},
		"dynamicCode":   {code},
		"password":      {""},
		"uuid":          {""},
		"answer1":       {""},
		"answer2":       {""},
		"otpCode":       {""},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, ReauthSubmitURL, strings.NewReader(form.Encode()))
	if err != nil {
		return Credential{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Referer", referer)
	req.Header.Set("X-Requested-With", "XMLHttpRequest")

	resp, err := c.http.DoNoRedirect(req)
	if err != nil {
		return Credential{}, err
	}
	bodyBytes, err := httpx.ReadBody(resp)
	if err != nil {
		return Credential{}, err
	}
	body := string(bodyBytes)

	if isRedirectStatus(resp.StatusCode) {
		location := resp.Header.Get("Location")
		if followReq, err := http.NewRequestWithContext(ctx, http.MethodGet, location, nil); err == nil {
			if follow, err := c.http.Do(followReq); err == nil {
				_, _ = httpx.ReadBody(follow)
				if follow.Request != nil && follow.Request.URL != nil && !strings.Contains(follow.Request.URL.String(), "/authserver/login") {
					c.invalidateLoginCache()
					return c.Credential(), nil
				}
			} else if strings.Contains(location, "ticket=") && !strings.Contains(location, "/authserver/login") {
				c.invalidateLoginCache()
				return c.Credential(), nil
			}
		}
	}

	if resp.StatusCode == http.StatusOK {
		var result map[string]any
		if json.Unmarshal(bodyBytes, &result) == nil {
			codeField, _ := result["code"].(string)
			if codeField == "" {
				codeField, _ = result["res"].(string)
			}
			if codeField == "reAuth_failed" || codeField == "reAuth_unauthorized" {
				return Credential{}, newError(ErrMFAFailed, "server rejected MFA code")
			}
		}
		if (strings.Contains(body, "reauth_error_submit") ||
			strings.Contains(body, "reAuth_failed") ||
			strings.Contains(body, "reAuth_unauthorized")) &&
			!strings.Contains(body, "reAuth_success") &&
			!strings.Contains(body, "loginSuccess") {
			return Credential{}, newError(ErrMFAFailed, "MFA page reported failure")
		}
	}

	if ok, err := c.IsAuthenticated(ctx); err == nil && ok {
		c.invalidateLoginCache()
		return c.Credential(), nil
	}

	return Credential{}, newError(ErrMFAFailed, "MFA submission did not produce a valid session")
}

// InitiateWechatMFA starts a WeChat QR scan MFA session.
func (c *Client) InitiateWechatMFA(ctx context.Context) (WechatMFAContext, error) {
	referer := CerBaseURL + "/authserver/reAuthCheck/reAuthLoginView.do?isMultifactor=true"
	success := url.QueryEscape(DefaultLoginService)
	u := fmt.Sprintf("%s?type=weixin&reAuth=2&success=%s&skipTmpReAuth=true", CombinedLoginURL, success)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return WechatMFAContext{}, err
	}
	req.Header.Set("Referer", referer)

	resp, err := c.http.DoNoRedirect(req)
	if err != nil {
		return WechatMFAContext{}, err
	}
	bodyBytes, err := httpx.ReadBody(resp)
	if err != nil {
		return WechatMFAContext{}, err
	}
	body := string(bodyBytes)

	var wxOAuthURL string
	if isRedirectStatus(resp.StatusCode) {
		wxOAuthURL = resp.Header.Get("Location")
		if wxOAuthURL == "" {
			return WechatMFAContext{}, newError(ErrProtocol, "combinedLogin.do returned redirect without Location")
		}
	} else if resp.StatusCode == http.StatusOK {
		final := ""
		if resp.Request != nil && resp.Request.URL != nil {
			final = resp.Request.URL.String()
		}
		if strings.Contains(final, "open.weixin.qq.com") {
			wxOAuthURL = final
		} else if m := metaRedirRe.FindStringSubmatch(body); len(m) > 1 {
			wxOAuthURL = m[1]
		} else {
			return WechatMFAContext{}, newError(ErrProtocol, "combinedLogin.do returned 200 without WeChat redirect")
		}
	} else {
		return WechatMFAContext{}, newError(ErrProtocol, "unexpected status %d from combinedLogin.do", resp.StatusCode)
	}

	parsed, err := url.Parse(wxOAuthURL)
	if err != nil {
		return WechatMFAContext{}, newError(ErrProtocol, "invalid WeChat OAuth URL: %v", err)
	}
	state := parsed.Query().Get("state")
	if state == "" {
		return WechatMFAContext{}, newError(ErrProtocol, "WeChat OAuth URL missing state parameter")
	}

	wxReq, err := http.NewRequestWithContext(ctx, http.MethodGet, wxOAuthURL, nil)
	if err != nil {
		return WechatMFAContext{}, err
	}
	wxResp, err := c.http.Do(wxReq)
	if err != nil {
		return WechatMFAContext{}, err
	}
	wxHTMLBytes, err := httpx.ReadBody(wxResp)
	if err != nil {
		return WechatMFAContext{}, err
	}
	qrMatch := wxQRCodeRe.FindStringSubmatch(string(wxHTMLBytes))
	if len(qrMatch) < 2 {
		return WechatMFAContext{}, newError(ErrProtocol, "could not extract WeChat QR UUID from OAuth page")
	}
	qrUUID := qrMatch[1]
	return WechatMFAContext{
		UUID:       qrUUID,
		State:      state,
		QRImageURL: fmt.Sprintf("https://open.weixin.qq.com/connect/qrcode/%s", qrUUID),
		OAuthURL:   wxOAuthURL,
	}, nil
}

// PollWechatQR polls WeChat QR scan status.
func (c *Client) PollWechatQR(ctx context.Context, qrUUID string, lastErrcode *int) (WechatQRPollResult, error) {
	u := fmt.Sprintf("%s?uuid=%s", WechatPollBase, url.QueryEscape(qrUUID))
	if lastErrcode != nil {
		u += "&last=" + strconv.Itoa(*lastErrcode)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return WechatQRPollResult{}, err
	}
	req.Header.Set("Referer", "https://open.weixin.qq.com/")
	resp, err := c.http.Do(req)
	if err != nil {
		return WechatQRPollResult{}, err
	}
	bodyBytes, err := httpx.ReadBody(resp)
	if err != nil {
		return WechatQRPollResult{}, err
	}
	text := string(bodyBytes)

	var errcodePtr *int
	if m := wxErrcodeRe.FindStringSubmatch(text); len(m) > 1 {
		if v, convErr := strconv.Atoi(m[1]); convErr == nil {
			errcodePtr = &v
		}
	}
	code := ""
	if m := wxCodeRe.FindStringSubmatch(text); len(m) > 1 {
		code = m[1]
	}

	if errcodePtr != nil {
		switch *errcodePtr {
		case 405:
			if code != "" {
				return WechatQRPollResult{Status: WechatQRConfirmed, Code: code, Errcode: errcodePtr}, nil
			}
		case 404:
			return WechatQRPollResult{Status: WechatQRScanned, Errcode: errcodePtr}, nil
		case 408, 403:
			return WechatQRPollResult{Status: WechatQRWaiting, Errcode: errcodePtr}, nil
		}
	}
	return WechatQRPollResult{Status: WechatQRExpired, Errcode: errcodePtr}, nil
}

// CompleteWechatMFA finishes CAS login after WeChat QR confirmation.
func (c *Client) CompleteWechatMFA(ctx context.Context, code, state string) (Credential, error) {
	callbackURL := fmt.Sprintf("%s?code=%s&state=%s", WechatCallbackURL, url.QueryEscape(code), url.QueryEscape(state))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, callbackURL, nil)
	if err != nil {
		return Credential{}, err
	}
	req.Header.Set("Referer", "https://open.weixin.qq.com/")
	resp, err := c.http.DoNoRedirect(req)
	if err != nil {
		return Credential{}, err
	}
	_, _ = httpx.ReadBody(resp)

	if resp.StatusCode == http.StatusOK {
		req2, err := http.NewRequestWithContext(ctx, http.MethodGet, AuthLoginURL, nil)
		if err != nil {
			return Credential{}, err
		}
		req2.Header.Set("Referer", callbackURL)
		resp, err = c.http.DoNoRedirect(req2)
		if err != nil {
			return Credential{}, err
		}
		_, _ = httpx.ReadBody(resp)
	}

	currentURL := callbackURL
	if resp.Request != nil && resp.Request.URL != nil {
		currentURL = resp.Request.URL.String()
	}

	for range 10 {
		if !isRedirectStatus(resp.StatusCode) {
			break
		}
		loc := resp.Header.Get("Location")
		if loc == "" {
			break
		}
		base, _ := url.Parse(currentURL)
		rel, err := url.Parse(loc)
		if err != nil {
			break
		}
		nextURL := base.ResolveReference(rel).String()
		if strings.Contains(nextURL, "ticket=") && !strings.Contains(nextURL, "/authserver/login") {
			followReq, err := http.NewRequestWithContext(ctx, http.MethodGet, nextURL, nil)
			if err != nil {
				break
			}
			r, err := c.http.Do(followReq)
			if err == nil {
				_, _ = httpx.ReadBody(r)
			}
			break
		}
		hopReq, err := http.NewRequestWithContext(ctx, http.MethodGet, nextURL, nil)
		if err != nil {
			break
		}
		resp, err = c.http.DoNoRedirect(hopReq)
		if err != nil {
			break
		}
		_, _ = httpx.ReadBody(resp)
		currentURL = nextURL
	}

	if ok, err := c.IsAuthenticated(ctx); err == nil && ok {
		c.invalidateLoginCache()
		return c.Credential(), nil
	}
	return Credential{}, newError(ErrProtocol, "WeChat MFA completed but session not established")
}

// LoginOptions configures the high-level blocking Login helper.
type LoginOptions struct {
	Username      string
	Password      string
	MFAMethod     MFAMethod
	CaptchaSolver func(CaptchaChallenge) (string, error)
	MFAHandler    func(MFAChallenge) (string, error)
}

// Login executes a complete CAS login flow including optional captcha and MFA callbacks.
func (c *Client) Login(ctx context.Context, opts LoginOptions) (Credential, error) {
	var captchaStr string
	captcha, err := c.FetchCaptcha(ctx, opts.Username)
	if err != nil {
		return Credential{}, err
	}
	if captcha != nil {
		if opts.CaptchaSolver == nil {
			return Credential{}, newError(ErrNeedCaptcha, "server requires captcha but no solver provided")
		}
		captchaStr, err = opts.CaptchaSolver(*captcha)
		if err != nil {
			return Credential{}, err
		}
	}

	step1, err := c.LoginStep1(ctx, opts.Username, opts.Password, captchaStr)
	if err != nil {
		return Credential{}, err
	}
	if step1.Authenticated {
		return c.Credential(), nil
	}
	if step1.NeedsMFA {
		if opts.MFAHandler == nil {
			return Credential{}, newError(ErrMFARequired, "server requires MFA but no handler provided")
		}
		method := opts.MFAMethod
		if method == "" {
			method = MFAMethodCpdaily
		}
		challenge, err := c.RequestMFACode(ctx, opts.Username, method)
		if err != nil {
			return Credential{}, err
		}
		code, err := opts.MFAHandler(challenge)
		if err != nil {
			return Credential{}, err
		}
		code = strings.TrimSpace(code)
		if code == "" {
			return Credential{}, newError(ErrMFAFailed, "empty MFA code")
		}
		return c.SubmitMFACode(ctx, challenge, code)
	}
	return Credential{}, newError(ErrProtocol, "LoginStep1 returned ambiguous result")
}

// Authorize issues a CAS service ticket for serviceURL and lands per-service cookies on target.
// If target is nil, a fresh httpx.Client is created. Rotated CAS-domain cookies are synced back.
func (c *Client) Authorize(ctx context.Context, serviceURL string, target *httpx.Client) (*httpx.Client, error) {
	if target == nil {
		target = httpx.NewClient(httpx.WithUserAgent(c.http.UserAgent))
	}
	c.Credential().Apply(target.Jar)

	authURL := fmt.Sprintf("%s?service=%s", AuthLoginURL, url.QueryEscape(serviceURL))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, authURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := target.Do(req)
	if err != nil {
		return nil, newError(ErrProtocol, "authorize redirect chain failed: %v", err)
	}
	bodyBytes, _ := httpx.ReadBody(resp)
	body := string(bodyBytes)

	finalURL := ""
	if resp.Request != nil && resp.Request.URL != nil {
		finalURL = resp.Request.URL.String()
	}
	finalParsed, _ := url.Parse(finalURL)
	casParsed, _ := url.Parse(AuthLoginURL)
	svcParsed, _ := url.Parse(serviceURL)
	onCAS := finalParsed != nil && casParsed != nil && finalParsed.Host == casParsed.Host

	if onCAS && IsIPFrozen(body) {
		return nil, newError(ErrIPBlocked, "IP 被认证网关冻结，请稍后再试或联系管理员")
	}
	if isUnauthenticatedLocation(finalURL) ||
		(onCAS && svcParsed != nil && svcParsed.Host != finalParsed.Host) ||
		(onCAS && IsReauthPage(body)) {
		return nil, newError(ErrNotAuthenticated, "CAS bounced back to login or MFA page; TGC missing or expired")
	}

	CredentialFromJar(target.Jar).Apply(c.http.Jar)
	return target, nil
}

// AcquireServiceTicket acquires a one-time Service Ticket for serviceURL, following same-origin redirects.
func (c *Client) AcquireServiceTicket(ctx context.Context, serviceURL string) (ServiceTicket, error) {
	parsedSvc, err := url.Parse(serviceURL)
	if err != nil || (parsedSvc.Scheme != "http" && parsedSvc.Scheme != "https") || parsedSvc.Host == "" {
		return ServiceTicket{}, newError(ErrProtocol, "invalid CAS service URL: %q", serviceURL)
	}

	casParsed, _ := url.Parse(AuthLoginURL)
	ticketClient := httpx.NewClient(httpx.WithUserAgent(c.http.UserAgent), httpx.WithMinDelay(0))
	ticketClient.NoRedirect.Transport = c.http.NoRedirect.Transport
	c.Credential().Apply(ticketClient.Jar)

	currentURL := fmt.Sprintf("%s?service=%s", AuthLoginURL, url.QueryEscape(serviceURL))
	const maxHops = 3

	for hop := 0; hop <= maxHops; hop++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, currentURL, nil)
		if err != nil {
			return ServiceTicket{}, err
		}
		resp, err := ticketClient.DoNoRedirect(req)
		if err != nil {
			return ServiceTicket{}, newError(ErrProtocol, "CAS ticket request failed: %v", err)
		}
		bodyBytes, _ := httpx.ReadBody(resp)
		body := string(bodyBytes)

		if isRedirectStatus(resp.StatusCode) {
			loc := resp.Header.Get("Location")
			if loc == "" {
				return ServiceTicket{}, newError(ErrProtocol, "CAS ticket redirect missing Location")
			}
			curParsed, _ := url.Parse(currentURL)
			locParsed, err := url.Parse(loc)
			if err != nil {
				return ServiceTicket{}, newError(ErrProtocol, "invalid redirect Location: %v", err)
			}
			resolved := curParsed.ResolveReference(locParsed)
			resolvedStr := resolved.String()

			if isUnauthenticatedLocation(resolvedStr) || isReauthLocation(resolvedStr) {
				return ServiceTicket{}, newError(ErrNotAuthenticated, "CAS requires login or secondary authentication")
			}
			if m := ticketRe.FindStringSubmatch(resolvedStr); len(m) > 1 {
				CredentialFromJar(ticketClient.Jar).Apply(c.http.Jar)
				return ServiceTicket{Ticket: m[1], RedirectURL: resolvedStr}, nil
			}
			if casParsed != nil && resolved.Host == casParsed.Host && hop < maxHops {
				currentURL = resolvedStr
				continue
			}
			return ServiceTicket{}, newError(ErrProtocol, "CAS redirect did not include a service ticket")
		}

		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			return ServiceTicket{}, newError(ErrNotAuthenticated, "CAS requires login or secondary authentication")
		}
		if resp.StatusCode >= 400 {
			return ServiceTicket{}, newError(ErrProtocol, "CAS ticket request returned HTTP %d", resp.StatusCode)
		}
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			if IsIPFrozen(body) {
				return ServiceTicket{}, newError(ErrIPBlocked, "IP 被认证网关冻结，请稍后再试或联系管理员")
			}
			if IsReauthPage(body) || isUnauthenticatedLocation(currentURL) {
				return ServiceTicket{}, newError(ErrNotAuthenticated, "CAS requires login or secondary authentication")
			}
		}
		return ServiceTicket{}, newError(ErrProtocol, "CAS did not issue a service ticket")
	}

	return ServiceTicket{}, newError(ErrProtocol, "CAS ticket acquisition exceeded redirect limit")
}

// GetServiceTicket is a convenience wrapper returning only the ST string.
func (c *Client) GetServiceTicket(ctx context.Context, serviceURL string) (string, error) {
	st, err := c.AcquireServiceTicket(ctx, serviceURL)
	if err != nil {
		return "", err
	}
	return st.Ticket, nil
}
