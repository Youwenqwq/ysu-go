package cas_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Youwenqwq/ysu-go/cas"
	"github.com/Youwenqwq/ysu-go/internal/httpx"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func respWith(status int, body string, headers map[string]string, req *http.Request) *http.Response {
	h := make(http.Header)
	for k, v := range headers {
		h.Set(k, v)
	}
	return &http.Response{
		StatusCode: status,
		Header:     h,
		Body:       io.NopCloser(strings.NewReader(body)),
		Request:    req,
	}
}

func TestEncryptPasswordAndCredentialFilter(t *testing.T) {
	enc, err := cas.EncryptPassword("secret123", "0123456789abcdef")
	if err != nil {
		t.Fatalf("EncryptPassword failed: %v", err)
	}
	if enc == "" || enc == "secret123" {
		t.Fatalf("expected encrypted base64 output, got %q", enc)
	}

	jar := httpx.NewJar()
	jar.Install([]httpx.CookieEntry{
		{Name: "CASTGC", Value: "TGT-1", Domain: "cer.ysu.edu.cn", Path: "/authserver", Secure: true},
		{Name: "JSESSIONID", Value: "svc-only", Domain: "cer.ysu.edu.cn", Path: "/personalInfo"},
		{Name: "OTHER", Value: "x", Domain: "jwxt.ysu.edu.cn", Path: "/"},
	})
	cred := cas.CredentialFromJar(jar)
	if len(cred.Cookies) != 1 || cred.Cookies[0].Name != "CASTGC" {
		t.Fatalf("expected only CASTGC cookie, got %+v", cred.Cookies)
	}

	p := filepath.Join(t.TempDir(), "cas.json")
	if err := cred.SaveFile(p); err != nil {
		t.Fatalf("SaveFile failed: %v", err)
	}
	loaded, err := cas.LoadCredentialFile(p)
	if err != nil || !loaded.HasTGC() {
		t.Fatalf("LoadCredentialFile failed: %v %+v", err, loaded)
	}
}

func TestInspectAuthStatusAndWechatMFA(t *testing.T) {
	c := cas.NewClient(nil, httpx.WithMinDelay(0), httpx.WithTransport(roundTripFunc(func(r *http.Request) (*http.Response, error) {
		switch {
		case strings.Contains(r.URL.Path, "/authserver/index.do"):
			return respWith(http.StatusFound, "", map[string]string{
				"Location": "https://cer.ysu.edu.cn/authserver/reAuthCheck/reAuthLoginView.do?isMultifactor=true",
			}, r), nil
		case strings.Contains(r.URL.Path, "combinedLogin.do"):
			return respWith(http.StatusFound, "", map[string]string{
				"Location": "https://open.weixin.qq.com/connect/qrconnect?appid=wx1&state=s99#wechat_redirect",
			}, r), nil
		case r.URL.Host == "open.weixin.qq.com":
			return respWith(http.StatusOK, `<img src="/connect/qrcode/061qrUUID"/>`, nil, r), nil
		case r.URL.Host == "lp.open.weixin.qq.com":
			return respWith(http.StatusOK, `window.wx_errcode=405;window.wx_code='code888';`, nil, r), nil
		default:
			return respWith(http.StatusNotFound, "", nil, r), nil
		}
	})))

	ctx := context.Background()
	st, err := c.InspectAuthStatus(ctx)
	if err != nil || st.Authenticated || !st.NeedsMFA {
		t.Fatalf("unexpected auth status: %+v err=%v", st, err)
	}

	wx, err := c.InitiateWechatMFA(ctx)
	if err != nil || wx.UUID != "061qrUUID" || wx.State != "s99" {
		t.Fatalf("unexpected wechat ctx: %+v err=%v", wx, err)
	}
	poll, err := c.PollWechatQR(ctx, wx.UUID, nil)
	if err != nil || poll.Status != cas.WechatQRConfirmed || poll.Code != "code888" {
		t.Fatalf("unexpected poll result: %+v err=%v", poll, err)
	}
}

func TestAcquireServiceTicketMultiHopAndIPFrozen(t *testing.T) {
	hops := 0
	c := cas.NewClient(nil, httpx.WithMinDelay(0), httpx.WithTransport(roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if strings.Contains(r.URL.Path, "/authserver/login") && hops == 0 {
			hops++
			return respWith(http.StatusFound, "", map[string]string{
				"Location": "https://cer.ysu.edu.cn/authserver/check?hop=1",
			}, r), nil
		}
		if strings.Contains(r.URL.Path, "/authserver/check") {
			return respWith(http.StatusFound, "", map[string]string{
				"Location": "https://jwxt.ysu.edu.cn/portal?ticket=ST-777-xyz",
			}, r), nil
		}
		return respWith(http.StatusOK, "IP freeze", nil, r), nil
	})))

	st, err := c.AcquireServiceTicket(context.Background(), "https://jwxt.ysu.edu.cn/portal")
	if err != nil || st.Ticket != "ST-777-xyz" {
		t.Fatalf("unexpected ST: %+v err=%v", st, err)
	}

	c2 := cas.NewClient(nil, httpx.WithMinDelay(0), httpx.WithTransport(roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return respWith(http.StatusOK, "IP freeze", nil, r), nil
	})))
	_, err = c2.InspectAuthStatus(context.Background())
	if !errors.Is(err, cas.ErrIPBlocked) {
		t.Fatalf("expected ErrIPBlocked, got %v", err)
	}
}
