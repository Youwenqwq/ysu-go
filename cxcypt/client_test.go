package cxcypt_test

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/Youwenqwq/ysu-go/cas"
	"github.com/Youwenqwq/ysu-go/internal/httpx"
	"github.com/Youwenqwq/ysu-go/cxcypt"
)

type rtFunc func(*http.Request) (*http.Response, error)

func (f rtFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestCXCYPTQueries(t *testing.T) {
	casClient := cas.NewClient(nil, httpx.WithMinDelay(0))
	sc := cxcypt.NewClient(casClient)

	rt := rtFunc(func(r *http.Request) (*http.Response, error) {
		switch {
		case strings.Contains(r.URL.Path, "/authserver/login"):
			r2 := r.Clone(r.Context())
			r2.URL, _ = r.URL.Parse("https://cxcypt.ysu.edu.cn/ysu_pt/System/Home/Index")
			return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("ok")), Request: r2}, nil
		case strings.Contains(r.URL.Path, "AccessSubsystem"):
			return &http.Response{
				StatusCode: 302,
				Header:     http.Header{"Location": []string{"https://cxcypt.ysu.edu.cn/ysu_xf/authserver/access?ticket=xyz"}},
				Body:       io.NopCloser(strings.NewReader("")),
				Request:    r,
			}, nil
		case strings.Contains(r.URL.Path, "authserver/access"):
			return &http.Response{
				StatusCode: 302,
				Header:     http.Header{"Location": []string{"https://cxcypt.ysu.edu.cn/ysu_xf/System/Home/Index"}},
				Body:       io.NopCloser(strings.NewReader("")),
				Request:    r,
			}, nil
		case strings.Contains(r.URL.Path, "/XueFen/SummaryQuery/Index"):
			html := `<table>
				<tr><th>账号</th><th>用户名</th><th>学院</th><th>专业</th><th>班级</th><th>年级</th><th>成绩</th><th>总学分</th></tr>
				<tr><td>2024001</td><td>张三</td><td>信息学院</td><td>软件工程</td><td>软工1班</td><td>2024</td><td>合格</td><td>3.5</td></tr>
			</table>`
			return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(html)), Request: r}, nil
		case strings.Contains(r.URL.Path, "/XueFen/Summary"):
			html := `<table>
				<tr><th>项目名称</th><th>取得成果年份</th><th>认定大类</th><th>认定小类</th><th>获奖等级或排名</th><th>参照分值</th><th>实际分值</th><th>成绩</th><th>学分申请人</th><th>所属班级</th><th>所属学院</th><th>所属批次</th><th>状态</th></tr>
				<tr><td>蓝桥杯省一</td><td>2025</td><td>学科竞赛</td><td>省级</td><td>一等奖</td><td>2.0</td><td>2.0</td><td>通过</td><td>张三</td><td>软工1班</td><td>信息学院</td><td>2025秋</td><td>已认定</td></tr>
			</table>`
			return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(html)), Request: r}, nil
		default:
			return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("ok")), Request: r}, nil
		}
	})
	casClient.HTTPClient().HTTP.Transport = rt
	casClient.HTTPClient().NoRedirect.Transport = rt
	sc.HTTPClient().HTTP.Transport = rt
	sc.HTTPClient().NoRedirect.Transport = rt

	ctx := context.Background()
	summary, err := sc.QueryCreditSummary(ctx)
	if err != nil {
		t.Fatalf("QueryCreditSummary failed: %v", err)
	}
	if summary.StudentID != "2024001" || summary.TotalCredits != 3.5 {
		t.Fatalf("unexpected credit summary: %+v", summary)
	}

	records, err := sc.QueryCreditRecords(ctx, 1)
	if err != nil {
		t.Fatalf("QueryCreditRecords failed: %v", err)
	}
	if len(records) != 1 || records[0].ItemName != "蓝桥杯省一" || records[0].ActualScore != 2.0 {
		t.Fatalf("unexpected credit records: %+v", records)
	}
}
