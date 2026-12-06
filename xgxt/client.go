// Package xgxt implements YSU student-affairs (综合测评) queries.
package xgxt

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"

	"github.com/Youwenqwq/ysu-go/cas"
	"github.com/Youwenqwq/ysu-go/internal/httpx"
)

const (
	BaseURL               = "https://xgxt.ysu.edu.cn"
	AppBaseURL            = BaseURL + "/xsfw/sys/zhcptybbapp"
	ServiceURL            = "http://xgxt.ysu.edu.cn/xsfw/sys/zhcptybbapp/*default/index.do"
	AppName               = "zhcptybbapp"
	EmapAppID             = "5275772372599202"
	AppConfigURL          = BaseURL + "/xsfw/sys/swpubapp/indexmenu/getAppConfig.do"
	SetRoleURL            = BaseURL + "/xsfw/sys/swpubapp/userinfo/setXgCommonAppRole.do"
	ChangeRoleURLTemplate = BaseURL + "/xsfw/sys/funauthapp/api/changeAppRole/" + AppName + "/%s.do"
)

// EvaluationTerm represents an available evaluation year/term.
type EvaluationTerm struct {
	Year        string         `json:"year"`
	Term        string         `json:"term"`
	Display     string         `json:"display"`
	IsDefault   bool           `json:"is_default"`
	Raw         map[string]any `json:"raw,omitempty"`
}

// Client is the xgxt client.
type Client struct {
	cas  *cas.Client
	http *httpx.Client

	mu        sync.Mutex
	roleReady bool
}

// NewClient creates an xgxt Client.
func NewClient(casClient *cas.Client) *Client {
	ua := ""
	if casClient != nil && casClient.HTTPClient() != nil {
		ua = casClient.HTTPClient().UserAgent
	}
	return &Client{
		cas:  casClient,
		http: httpx.NewClient(httpx.WithUserAgent(ua)),
	}
}

func (c *Client) ensureAuthorized(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	hasCookie := false
	for _, ck := range c.http.Jar.All() {
		if strings.Contains(strings.ToLower(ck.Domain), "xgxt.ysu.edu.cn") {
			hasCookie = true
			break
		}
	}
	if !hasCookie {
		if _, err := c.cas.Authorize(ctx, ServiceURL, c.http); err != nil {
			return err
		}
	}
	if !c.roleReady {
		if err := c.ensureAppRole(ctx); err != nil {
			return err
		}
		c.roleReady = true
	}
	return nil
}

func (c *Client) rawPost(ctx context.Context, fullURL string, form url.Values) (map[string]any, error) {
	if form == nil {
		form = url.Values{}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, fullURL, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=UTF-8")
	req.Header.Set("X-Requested-With", "XMLHttpRequest")
	req.Header.Set("Accept", "application/json, text/javascript, */*; q=0.01")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	body, err := httpx.ReadBody(resp)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return nil, fmt.Errorf("xgxt: unauthorized (%d)", resp.StatusCode)
	}
	var out map[string]any
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("xgxt: non-JSON response from %s", fullURL)
	}
	return out, nil
}

func (c *Client) ensureAppRole(ctx context.Context) error {
	cfg, err := c.rawPost(ctx, AppConfigURL, url.Values{
		"appId":   {EmapAppID},
		"appName": {AppName},
	})
	if err != nil {
		return err
	}
	data, _ := cfg["data"].(map[string]any)
	active, _ := data["activeRole"].(map[string]any)
	roleID, _ := active["id"].(string)
	if roleID == "" {
		return nil
	}
	param, _ := json.Marshal(map[string]string{"ROLEID": roleID})
	if _, err := c.rawPost(ctx, SetRoleURL, url.Values{"requestParamStr": {string(param)}}); err != nil {
		return err
	}
	_, err = c.rawPost(ctx, fmt.Sprintf(ChangeRoleURLTemplate, url.PathEscape(roleID)), nil)
	return err
}

func (c *Client) post(ctx context.Context, relPath string, form url.Values) (map[string]any, error) {
	if err := c.ensureAuthorized(ctx); err != nil {
		return nil, err
	}
	res, err := c.rawPost(ctx, AppBaseURL+"/"+strings.TrimPrefix(relPath, "/"), form)
	if err != nil {
		return nil, err
	}
	return res, nil
}

// QueryEvaluationTerms lists available evaluation terms.
func (c *Client) QueryEvaluationTerms(ctx context.Context) ([]EvaluationTerm, error) {
	res, err := c.post(ctx, "modules/evaluationApplyController/getCpxnxq.do", nil)
	if err != nil {
		return nil, err
	}
	datas, _ := res["datas"].(map[string]any)
	node, _ := datas["getCpxnxq"].(map[string]any)
	rows, _ := node["rows"].([]any)
	out := make([]EvaluationTerm, 0, len(rows))
	for _, item := range rows {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		out = append(out, EvaluationTerm{
			Year:      fmt.Sprint(m["CPXN"]),
			Term:      fmt.Sprint(m["CPXQ"]),
			Display:   fmt.Sprint(m["CPXNXQ"]),
			IsDefault: fmt.Sprint(m["SFMR"]) == "1",
			Raw:       m,
		})
	}
	return out, nil
}

// QueryEvaluationResult fetches comprehensive evaluation result for year & term.
func (c *Client) QueryEvaluationResult(ctx context.Context, year, term string) (map[string]any, error) {
	return c.post(ctx, "modules/evaluationApplyController/getEvaluationResultsByXn.do", url.Values{
		"CPXN": {year},
		"CPXQ": {term},
	})
}

// QueryEvaluationIndicators fetches evaluation indicator details.
func (c *Client) QueryEvaluationIndicators(ctx context.Context, year, term string) (map[string]any, error) {
	return c.post(ctx, "modules/zccj/tjsqhqxqzbxx.do", url.Values{
		"CPXN":       {year},
		"CPXQ":       {term},
		"pageSize":   {"200"},
		"pageNumber": {"1"},
	})
}

// QueryEvaluationRadar fetches radar chart comparison data.
func (c *Client) QueryEvaluationRadar(ctx context.Context, year, term string) (map[string]any, error) {
	return c.post(ctx, "modules/evaluationApplyController/getRedar.do", url.Values{
		"CPXN": {year},
		"CPXQ": {term},
	})
}

// QueryYearScoreStatics fetches year-over-year score overview.
func (c *Client) QueryYearScoreStatics(ctx context.Context) (map[string]any, error) {
	return c.post(ctx, "modules/evaluationApplyController/getYearCjStatic.do", nil)
}

// QueryAcademicReportYears fetches available academic report years.
func (c *Client) QueryAcademicReportYears(ctx context.Context) (map[string]any, error) {
	return c.post(ctx, "modules/evaluationBjhpController/getFiveYears.do", nil)
}

// QueryAcademicReport fetches academic report rows for a year.
func (c *Client) QueryAcademicReport(ctx context.Context, year string, pageNumber, pageSize int) (map[string]any, error) {
	if pageNumber <= 0 {
		pageNumber = 1
	}
	if pageSize <= 0 {
		pageSize = 100
	}
	return c.post(ctx, "modules/public/xycjbg.do", url.Values{
		"XN":         {year},
		"pageNumber": {fmt.Sprint(pageNumber)},
		"pageSize":   {fmt.Sprint(pageSize)},
	})
}
