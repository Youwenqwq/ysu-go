package ldxt_test

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/Youwenqwq/ysu-go/cas"
	"github.com/Youwenqwq/ysu-go/internal/httpx"
	"github.com/Youwenqwq/ysu-go/ldxt"
)

type rtFunc func(*http.Request) (*http.Response, error)

func (f rtFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestLDXTAuthorizeAndQueries(t *testing.T) {
	casClient := cas.NewClient(nil, httpx.WithMinDelay(0))
	lc := ldxt.NewClient(casClient)

	rt := rtFunc(func(r *http.Request) (*http.Response, error) {
		switch {
		case strings.Contains(r.URL.Path, "/authserver/login"):
			r2 := r.Clone(r.Context())
			r2.URL, _ = r.URL.Parse("https://ldxt.ysu.edu.cn/About/UnifiedAuthenticationLogin")
			return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("ok")), Request: r2}, nil
		case r.Method == http.MethodPost && strings.Contains(r.URL.Path, "/About/UnifiedAuthenticationLogin"):
			return &http.Response{
				StatusCode: 200,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(`{"Success":true,"Data":{"Url":"/System/User/LoginRole"}}`)),
				Request:    r,
			}, nil
		case strings.Contains(r.URL.Path, "/XueFen/SummaryQuery/Index"):
			html := `<table>
				<tr><th>学生学号</th><th>学生姓名</th><th>学院</th><th>专业</th><th>班级</th><th>年级</th><th>学制</th><th>劳动时长</th><th>总学分</th></tr>
				<tr><td>2024001</td><td>张三</td><td>信息学院</td><td>计算机</td><td>计科1班</td><td>2024</td><td>4</td><td>16.5</td><td>1.0</td></tr>
			</table>`
			return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(html)), Request: r}, nil
		case strings.Contains(r.URL.Path, "/XueFen/Summary"):
			html := `<table>
				<tr><th>学期</th><th>活动名称</th><th>活动大类</th><th>所属学院</th><th>活动时间</th><th>组织老师</th><th>劳动时长</th><th>学生</th><th>状态</th></tr>
				<tr><td>2025-2026-1</td><td>校园清扫</td><td>日常生活劳动</td><td>信息学院</td><td>2026-03-01 08:00 至 2026-03-01 10:00</td><td>李老师</td><td>2.0</td><td>张三</td><td>已通过</td></tr>
			</table>`
			return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(html)), Request: r}, nil
		default:
			return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("ok")), Request: r}, nil
		}
	})
	casClient.HTTPClient().HTTP.Transport = rt
	casClient.HTTPClient().NoRedirect.Transport = rt
	lc.HTTPClient().HTTP.Transport = rt
	lc.HTTPClient().NoRedirect.Transport = rt

	ctx := context.Background()
	summary, err := lc.QueryLaborSummary(ctx)
	if err != nil {
		t.Fatalf("QueryLaborSummary failed: %v", err)
	}
	if summary.StudentID != "2024001" || summary.TotalHours != 16.5 || summary.TotalCredits != 1.0 {
		t.Fatalf("unexpected labor summary: %+v", summary)
	}

	records, err := lc.QueryLaborRecords(ctx, 1)
	if err != nil {
		t.Fatalf("QueryLaborRecords failed: %v", err)
	}
	if len(records) != 1 || records[0].Name != "校园清扫" || records[0].TimeStart != "2026-03-01 08:00" {
		t.Fatalf("unexpected labor records: %+v", records)
	}
}
