// Package cas implements Yanshan University's unified identity authentication (CAS) client.
package cas

import (
	"errors"
	"fmt"
	"path/filepath"
	"os"
)

const (
	CerBaseURL           = "https://cer.ysu.edu.cn"
	AuthLoginURL         = CerBaseURL + "/authserver/login"
	AuthLogoutURL        = CerBaseURL + "/authserver/logout"
	AuthIndexURL         = CerBaseURL + "/authserver/index.do"
	CheckCaptchaURL      = CerBaseURL + "/authserver/checkNeedCaptcha.htl"
	GetCaptchaURL        = CerBaseURL + "/authserver/getCaptcha.htl"
	ReauthTypeURL        = CerBaseURL + "/authserver/reAuthCheck/changeReAuthType.do"
	ReauthSendCodeURL    = CerBaseURL + "/authserver/dynamicCode/getDynamicCodeByReauth.do"
	ReauthSubmitURL      = CerBaseURL + "/authserver/reAuthCheck/reAuthSubmit.do"
	BfpInfoURL           = CerBaseURL + "/authserver/bfp/info"
	CombinedLoginURL     = CerBaseURL + "/authserver/combinedLogin.do"
	WechatCallbackURL    = CerBaseURL + "/authserver/callback"
	WechatPollBase       = "https://lp.open.weixin.qq.com/connect/l/qrconnect"
	DefaultLoginService  = CerBaseURL + "/personalInfo/personCenter/index.html"
	MfaFingerprintCookie = "MULTIFACTOR_BROWSER_FINGERPRINT"
	CasCookieDomain      = "cer.ysu.edu.cn"
)

// DefaultCredentialPath returns ~/.config/ysu-sdk/cas.json.
func DefaultCredentialPath() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return "cas.json"
	}
	return filepath.Join(home, ".config", "ysu-sdk", "cas.json")
}

// MFAMethod identifies supported second-factor methods.
type MFAMethod string

const (
	MFAMethodSMS     MFAMethod = "sms"
	MFAMethodCpdaily MFAMethod = "cpdaily"
	MFAMethodWeixin  MFAMethod = "weixin"
)

var mfaMethodToCode = map[MFAMethod]string{
	MFAMethodSMS:     "3",
	MFAMethodCpdaily: "5",
	MFAMethodWeixin:  "8",
}

var mfaMethodToAuthCodeType = map[MFAMethod]string{
	MFAMethodSMS:     "reAuthDynamicCodeType",
	MFAMethodCpdaily: "reAuthCpdailyDynamicCodeType",
	MFAMethodWeixin:  "8",
}

// Sentinel errors for CAS authentication.
var (
	ErrNeedCaptcha      = errors.New("cas: captcha required")
	ErrIPBlocked        = errors.New("cas: ip blocked by gateway")
	ErrLoginFailed      = errors.New("cas: login failed")
	ErrMFARequired      = errors.New("cas: mfa required")
	ErrMFAFailed        = errors.New("cas: mfa failed")
	ErrNotAuthenticated = errors.New("cas: not authenticated")
	ErrProtocol         = errors.New("cas: protocol error")
)

// Error wraps a sentinel CAS error with a descriptive message.
type Error struct {
	Kind    error
	Message string
}

func (e *Error) Error() string {
	if e.Message != "" {
		return e.Message
	}
	return e.Kind.Error()
}

func (e *Error) Unwrap() error {
	return e.Kind
}

func newError(kind error, format string, args ...any) error {
	return &Error{Kind: kind, Message: fmt.Sprintf(format, args...)}
}

// CaptchaChallenge contains the PNG image bytes of a captcha challenge.
type CaptchaChallenge struct {
	ImagePNG []byte `json:"image_png"`
}

// MFAChallenge represents an initiated SMS/Cpdaily MFA code challenge.
type MFAChallenge struct {
	Method     MFAMethod      `json:"method"`
	MethodCode string         `json:"method_code"`
	MobileHint string         `json:"mobile_hint"`
	Username   string         `json:"username"`
	Raw        map[string]any `json:"raw,omitempty"`
}

// Step1Result is returned by LoginStep1.
type Step1Result struct {
	Authenticated bool   `json:"authenticated"`
	NeedsMFA      bool   `json:"needs_mfa"`
	Username      string `json:"username"`
}

// AuthStatus represents fine-grained authentication state.
type AuthStatus struct {
	Authenticated bool `json:"authenticated"`
	NeedsMFA      bool `json:"needs_mfa"`
}

// WechatMFAContext holds QR parameters for WeChat scan MFA.
type WechatMFAContext struct {
	UUID       string `json:"uuid"`
	State      string `json:"state"`
	QRImageURL string `json:"qr_image_url"`
	OAuthURL   string `json:"oauth_url"`
}

// WechatQRStatus represents QR polling states.
type WechatQRStatus string

const (
	WechatQRWaiting   WechatQRStatus = "waiting"
	WechatQRScanned   WechatQRStatus = "scanned"
	WechatQRConfirmed WechatQRStatus = "confirmed"
	WechatQRExpired   WechatQRStatus = "expired"
)

// WechatQRPollResult is returned by PollWechatQR.
type WechatQRPollResult struct {
	Status  WechatQRStatus `json:"status"`
	Code    string         `json:"code,omitempty"`
	Errcode *int           `json:"errcode,omitempty"`
}

// ServiceTicket holds an issued CAS ST and its redirect URL.
type ServiceTicket struct {
	Ticket      string `json:"ticket"`
	RedirectURL string `json:"redirect_url"`
}
