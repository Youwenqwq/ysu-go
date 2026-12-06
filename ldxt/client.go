// Package ldxt implements YSU labor education (劳动教育) queries.
package ldxt

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"

	"github.com/Youwenqwq/ysu-go/cas"
	"github.com/Youwenqwq/ysu-go/internal/htmlx"
	"github.com/Youwenqwq/ysu-go/internal/httpx"
)

const (
	BaseURL          = "https://ldxt.ysu.edu.cn"
	LoginPath        = "/System/User/Login"
	SSOPath          = "/About/UnifiedAuthenticationLogin"
	HomePath         = "/System/Home/Index"
	SummaryPath      = "/XueFen/Summary"
	SummaryQueryPath = "/XueFen/SummaryQuery/Index"
	EnrollPath       = "/XueFen/Enroll/Index"
)

// LaborRecord represents one labor education participation record.
type LaborRecord struct {
	Term       string            `json:"term"`
	Name       string            `json:"name"`
	Category   string            `json:"category"`
	Department string            `json:"department"`
	TimeStart  string            `json:"time_start"`
	TimeEnd    string            `json:"time_end"`
	Teacher    string            `json:"teacher"`
	Hours      float64           `json:"hours"`
	Student    string            `json:"student"`
	Status     string            `json:"status"`
	Raw        map[string]string `json:"raw,omitempty"`
}

// LaborSummary represents overall labor hours and credits summary.
type LaborSummary struct {
	StudentID    string            `json:"student_id"`
	Name         string            `json:"name"`
	Department   string            `json:"department"`
	Major        string            `json:"major"`
	ClassName    string            `json:"class_name"`
	Grade        string            `json:"grade"`
	Schooling    string            `json:"schooling"`
	TotalHours   float64           `json:"total_hours"`
	TotalCredits float64           `json:"total_credits"`
	Raw          map[string]string `json:"raw,omitempty"`
}

// EnrollableActivity represents an enrollable labor education activity.
type EnrollableActivity struct {
	Name        string            `json:"name"`
	Category    string            `json:"category"`
	TimeStart   string            `json:"time_start"`
	TimeEnd     string            `json:"time_end"`
	Location    string            `json:"location"`
	Hours       float64           `json:"hours"`
	Description string            `json:"description"`
	Department  string            `json:"department"`
	EnrollStart string            `json:"enroll_start"`
	EnrollEnd   string            `json:"enroll_end"`
	IsEnrolled  bool              `json:"is_enrolled"`
	Operation   string            `json:"operation"`
	Raw         map[string]string `json:"raw,omitempty"`
}

// Client is the ldxt client.
type Client struct {
	cas  *cas.Client
	http *httpx.Client

	mu         sync.Mutex
	authorized bool
}

// NewClient creates an ldxt Client.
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

// HTTPClient returns the underlying httpx.Client.
func (c *Client) HTTPClient() *httpx.Client {
	return c.http
}

func (c *Client) ensureAuthorized(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.authorized {
		return nil
	}

	ssoURL := BaseURL + SSOPath
	if _, err := c.cas.Authorize(ctx, ssoURL, c.http); err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, ssoURL, nil)
	if err != nil {
		return err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("ldxt: SSO finalize request failed: %w", err)
	}
	body, err := httpx.ReadBody(resp)
	if err != nil {
		return err
	}
	var payload struct {
		Success bool   `json:"Success"`
		Message string `json:"Message"`
		Data    struct {
			Url string `json:"Url"`
		} `json:"Data"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return fmt.Errorf("ldxt: non-JSON response from %s", ssoURL)
	}
	if !payload.Success {
		return fmt.Errorf("ldxt: SSO finalize rejected: %s", payload.Message)
	}

	nextPath := payload.Data.Url
	if nextPath == "" {
		nextPath = HomePath
	}
	if _, err := c.getPage(ctx, nextPath, nil); err != nil {
		return err
	}
	c.authorized = true
	return nil
}

func (c *Client) getPage(ctx context.Context, path string, params url.Values) (string, error) {
	u := path
	if !strings.HasPrefix(path, "http://") && !strings.HasPrefix(path, "https://") {
		if !strings.HasPrefix(path, "/") {
			path = "/" + path
		}
		u = BaseURL + path
	}
	if len(params) > 0 {
		u += "?" + params.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return "", err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return "", err
	}
	b, err := httpx.ReadBody(resp)
	if err != nil {
		return "", err
	}
	if resp.Request != nil && resp.Request.URL != nil &&
		strings.EqualFold(strings.TrimRight(resp.Request.URL.Path, "/"), LoginPath) {
		return "", fmt.Errorf("ldxt: session expired")
	}
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("ldxt: HTTP %d from %s", resp.StatusCode, u)
	}
	return string(b), nil
}

func (c *Client) getTable(ctx context.Context, path string, params url.Values) (htmlx.TableData, error) {
	if err := c.ensureAuthorized(ctx); err != nil {
		return htmlx.TableData{}, err
	}
	htmlStr, err := c.getPage(ctx, path, params)
	if err != nil && strings.Contains(err.Error(), "session expired") {
		c.mu.Lock()
		c.authorized = false
		c.mu.Unlock()
		if aerr := c.ensureAuthorized(ctx); aerr != nil {
			return htmlx.TableData{}, aerr
		}
		htmlStr, err = c.getPage(ctx, path, params)
	}
	if err != nil {
		return htmlx.TableData{}, err
	}
	tables := htmlx.ParseTables(htmlStr)
	if len(tables) == 0 {
		return htmlx.TableData{}, nil
	}
	return tables[0], nil
}

func colMap(headers []string) map[string]int {
	m := make(map[string]int, len(headers))
	for i, h := range headers {
		m[strings.TrimSpace(h)] = i
	}
	return m
}

func cell(row []string, cols map[string]int, header string) string {
	idx, ok := cols[header]
	if !ok || idx < 0 || idx >= len(row) {
		return ""
	}
	return strings.TrimSpace(row[idx])
}

func zipRaw(headers, row []string) map[string]string {
	m := make(map[string]string, len(headers))
	for i, h := range headers {
		if i < len(row) {
			m[h] = row[i]
		}
	}
	return m
}

func toFloat(s string) float64 {
	v, _ := strconv.ParseFloat(strings.TrimSpace(s), 64)
	return v
}

func splitTimeRange(s string) (string, string) {
	for _, sep := range []string{"至", "~", " - "} {
		if parts := strings.SplitN(s, sep, 2); len(parts) == 2 {
			return strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
		}
	}
	return strings.TrimSpace(s), ""
}

// QueryLaborRecords fetches labor duration records.
func (c *Client) QueryLaborRecords(ctx context.Context, page int) ([]LaborRecord, error) {
	p := url.Values{"PageSize": {"200"}}
	if page > 0 {
		p.Set("pageIndex", fmt.Sprint(page))
	}
	tbl, err := c.getTable(ctx, SummaryPath, p)
	if err != nil {
		return nil, err
	}
	cols := colMap(tbl.Headers)
	out := make([]LaborRecord, 0, len(tbl.Rows))
	for _, r := range tbl.Rows {
		ts, te := splitTimeRange(cell(r, cols, "活动时间"))
		out = append(out, LaborRecord{
			Term:       cell(r, cols, "学期"),
			Name:       cell(r, cols, "活动名称"),
			Category:   cell(r, cols, "活动大类"),
			Department: cell(r, cols, "所属学院"),
			TimeStart:  ts,
			TimeEnd:    te,
			Teacher:    cell(r, cols, "组织老师"),
			Hours:      toFloat(cell(r, cols, "劳动时长")),
			Student:    cell(r, cols, "学生"),
			Status:     cell(r, cols, "状态"),
			Raw:        zipRaw(tbl.Headers, r),
		})
	}
	return out, nil
}

// QueryLaborSummary fetches labor credit summary.
func (c *Client) QueryLaborSummary(ctx context.Context) (LaborSummary, error) {
	tbl, err := c.getTable(ctx, SummaryQueryPath, nil)
	if err != nil {
		return LaborSummary{}, err
	}
	if len(tbl.Rows) == 0 {
		return LaborSummary{}, fmt.Errorf("ldxt: no summary row found")
	}
	cols := colMap(tbl.Headers)
	r := tbl.Rows[0]
	return LaborSummary{
		StudentID:    cell(r, cols, "学生学号"),
		Name:         cell(r, cols, "学生姓名"),
		Department:   cell(r, cols, "学院"),
		Major:        cell(r, cols, "专业"),
		ClassName:    cell(r, cols, "班级"),
		Grade:        cell(r, cols, "年级"),
		Schooling:    cell(r, cols, "学制"),
		TotalHours:   toFloat(cell(r, cols, "劳动时长")),
		TotalCredits: toFloat(cell(r, cols, "总学分")),
		Raw:          zipRaw(tbl.Headers, r),
	}, nil
}

// QueryEnrollableActivities fetches enrollable labor activities.
func (c *Client) QueryEnrollableActivities(ctx context.Context) ([]EnrollableActivity, error) {
	tbl, err := c.getTable(ctx, EnrollPath, nil)
	if err != nil {
		return nil, err
	}
	cols := colMap(tbl.Headers)
	out := make([]EnrollableActivity, 0, len(tbl.Rows))
	for _, r := range tbl.Rows {
		ts, te := splitTimeRange(cell(r, cols, "活动时间"))
		es, ee := splitTimeRange(cell(r, cols, "报名时间"))
		out = append(out, EnrollableActivity{
			Name:        cell(r, cols, "活动名称"),
			Category:    cell(r, cols, "活动大类"),
			TimeStart:   ts,
			TimeEnd:     te,
			Location:    cell(r, cols, "活动地点"),
			Hours:       toFloat(cell(r, cols, "劳动时长")),
			Description: cell(r, cols, "活动说明"),
			Department:  cell(r, cols, "所属学院"),
			EnrollStart: es,
			EnrollEnd:   ee,
			IsEnrolled:  cell(r, cols, "是否报名") == "是",
			Operation:   cell(r, cols, "操作"),
			Raw:         zipRaw(tbl.Headers, r),
		})
	}
	return out, nil
}
