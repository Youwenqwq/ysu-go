package xkjs_test

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/Youwenqwq/ysu-go/cas"
	"github.com/Youwenqwq/ysu-go/internal/httpx"
	"github.com/Youwenqwq/ysu-go/xkjs"
)

type rtFunc func(*http.Request) (*http.Response, error)

func (f rtFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestSearchStudentsAndTeachers(t *testing.T) {
	casClient := cas.NewClient(nil, httpx.WithMinDelay(0))
	xc := xkjs.NewClient(casClient)

	rt := rtFunc(func(r *http.Request) (*http.Response, error) {
		switch {
		case strings.Contains(r.URL.Path, "/authserver/login"):
			r2 := r.Clone(r.Context())
			r2.URL, _ = r.URL.Parse("https://cxcypt.ysu.edu.cn/ysu_pt/System/Home/Index")
			return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("ok")), Request: r2}, nil
		case strings.Contains(r.URL.Path, "AccessSubsystem"):
			if got, want := r.URL.String(), "https://cxcypt.ysu.edu.cn/ysu_pt/System/Platform/AccessSubsystem/e3090712-0609-404a-ade1-6a76ad8d90b1"; got != want {
				t.Errorf("subsystem bridge URL = %q, want %q", got, want)
			}
			return &http.Response{
				StatusCode: 302,
				Header:     http.Header{"Location": []string{"https://cxcypt.ysu.edu.cn/ysu_xkjs/authserver/access?ticket=abc"}},
				Body:       io.NopCloser(strings.NewReader("")),
				Request:    r,
			}, nil
		case strings.Contains(r.URL.Path, "authserver/access"):
			return &http.Response{
				StatusCode: 302,
				Header:     http.Header{"Location": []string{"https://cxcypt.ysu.edu.cn/ysu_xkjs/System/Home/Index"}},
				Body:       io.NopCloser(strings.NewReader("")),
				Request:    r,
			}, nil
		case strings.Contains(r.URL.Path, "SearchStudentPageList"):
			html := `<table>
				<tr data-value="u-1">
					<td data-name="UserName" data-value="张三">张三</td>
					<td data-name="UserAccount" data-value="2024001">2024001</td>
					<td data-name="XueYuanName" data-value="信息学院">信息学院</td>
					<td data-name="ZhuanYeName" data-value="软件工程">软件工程</td>
					<td><a data-command="choose" data-mode="add">添加</a></td>
				</tr>
			</table>
			<div>共2页15条记录，当前显示：第 1 页</div>`
			return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(html)), Request: r}, nil
		case strings.Contains(r.URL.Path, "SearchTeacherPageList"):
			html := `<table>
				<tr id="choose-teacher-11111111-2222-3333-4444-555555555555" data-value="t-1">
					<td data-name="UserName" data-value="李四">李四</td>
					<td data-name="UserAccount" data-value="10001">10001</td>
					<td data-name="XueYuanName" data-value="信息学院">信息学院</td>
					<td><a data-command="choose" data-mode="remove">移除</a></td>
				</tr>
			</table>
			<div>共1页1条记录，当前显示：第 1 页</div>`
			return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(html)), Request: r}, nil
		default:
			return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
		}
	})
	casClient.HTTPClient().HTTP.Transport = rt
	casClient.HTTPClient().NoRedirect.Transport = rt
	xc.HTTPClient().HTTP.Transport = rt
	xc.HTTPClient().NoRedirect.Transport = rt

	ctx := context.Background()
	stPage, err := xc.SearchStudents(ctx, xkjs.StudentQuery{Name: "张三"})
	if err != nil {
		t.Fatalf("SearchStudents failed: %v", err)
	}
	if stPage.PageCount != 2 || stPage.TotalRecords != 15 || len(stPage.Items) != 1 || stPage.Items[0].Account != "2024001" {
		t.Fatalf("unexpected student page: %+v", stPage)
	}

	tPage, err := xc.SearchTeachers(ctx, xkjs.TeacherQuery{Name: "李四"})
	if err != nil {
		t.Fatalf("SearchTeachers failed: %v", err)
	}
	if len(tPage.Items) != 1 || !tPage.Items[0].Selected || tPage.Items[0].RowID != "11111111-2222-3333-4444-555555555555" {
		t.Fatalf("unexpected teacher page: %+v", tPage)
	}
}
