package jwxt_test

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/Youwenqwq/ysu-go/cas"
	"github.com/Youwenqwq/ysu-go/internal/httpx"
	"github.com/Youwenqwq/ysu-go/jwxt"
)

type rtFunc func(*http.Request) (*http.Response, error)

func (f rtFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestGradeLetters(t *testing.T) {
	if got := jwxt.LetterOfScore(97, "2024-2025-1"); got != "A+" {
		t.Fatalf("expected A+, got %s", got)
	}
	if got := jwxt.LetterOfScore(78, "2022-2023-1"); got != "B-" {
		t.Fatalf("expected B-, got %s", got)
	}
	if got := jwxt.LetterOfScore(66, "2020-2021-1"); got != "D+" {
		t.Fatalf("expected D+, got %s", got)
	}
	if got, ok := jwxt.LetterOfGradeLevel("优秀"); !ok || got != "A" {
		t.Fatalf("expected A, got %s %v", got, ok)
	}
	if got := jwxt.LetterOfGPA(4.5); got != "A+" {
		t.Fatalf("expected A+, got %s", got)
	}
}

func TestJWXTQueryStudentInfoAndGrades(t *testing.T) {
	casClient := cas.NewClient(nil, httpx.WithMinDelay(0))
	jc := jwxt.NewClient(casClient)
	jc.HTTPClient().Jar.Install([]httpx.CookieEntry{
		{Name: "JSESSIONID", Value: "js-1", Domain: "jwxt.ysu.edu.cn", Path: "/"},
	})
	rt := rtFunc(func(r *http.Request) (*http.Response, error) {
		var body string
		switch {
		case strings.Contains(r.URL.Path, "appShow.do"):
			h := make(http.Header)
			h.Add("Set-Cookie", "_WEU=weu-for-"+r.URL.Query().Get("id")+"; Path=/; Domain=jwxt.ysu.edu.cn")
			return &http.Response{StatusCode: 200, Header: h, Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
		case strings.Contains(r.URL.Path, "cxxsjbxxlb.do"):
			body = `{"code":"0","datas":{"cxxsjbxxlb":{"rows":[{"XH":"2024001","XM":"张三","YXDM_DISPLAY":"信息学院"}]}}}`
		case strings.Contains(r.URL.Path, "xscjcx.do"):
			body = `{"code":"0","datas":{"xscjcx":{"rows":[{"XNXQDM":"2025-2026-1","KCH":"CS101","XSKCM":"程序设计","XF":3.5,"ZCJ":95,"XFJD":4.3,"SFJG":"1","SFYX":"1"}]}}}`
		default:
			body = `{"code":"0","datas":{}}`
		}
		return &http.Response{
			StatusCode: 200,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader(body)),
			Request:    r,
		}, nil
	})
	jc.HTTPClient().HTTP.Transport = rt
	jc.HTTPClient().NoRedirect.Transport = rt

	ctx := context.Background()
	info, err := jc.QueryStudentInfo(ctx)
	if err != nil || info.StudentID != "2024001" || info.Name != "张三" {
		t.Fatalf("unexpected student info: %+v err=%v", info, err)
	}
	grades, err := jc.QueryGrades(ctx, "2025-2026-1", "")
	if err != nil || len(grades) != 1 || grades[0].CourseName != "程序设计" || grades[0].Credits != 3.5 {
		t.Fatalf("unexpected grades: %+v err=%v", grades, err)
	}
}
