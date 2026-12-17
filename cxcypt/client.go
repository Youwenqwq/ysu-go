// Package cxcypt implements YSU innovation credit (双创学分认定) queries.
package cxcypt

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/Youwenqwq/ysu-go/cas"
	"github.com/Youwenqwq/ysu-go/internal/htmlx"
	"github.com/Youwenqwq/ysu-go/internal/httpx"
)

const (
	PtBaseURL           = "https://cxcypt.ysu.edu.cn/ysu_pt"
	PtCASLoginURL       = PtBaseURL + "/UnifiedAuth/CASLogin"
	SubsystemBridgePath = "/System/Platform/AccessSubsystem/e3090712-0609-404a-ade1-6a76ad8d90b1"
	PtHomeURL           = PtBaseURL + "/System/Home/Index"

	BaseURL          = "https://cxcypt.ysu.edu.cn/ysu_xf"
	LoginPath        = "/System/User/Login"
	HomePath         = "/System/Home/Index"
	DeclarePath      = "/XueFen/Declare/Index"
	SummaryPath      = "/XueFen/Summary"
	SummaryQueryPath = "/XueFen/SummaryQuery/Index"
	CompetitionPath  = "/JingSai/Declare/Index"
	ActivityPath     = "/HuoDongKu/Declare/Index"
)

var pagerRe = regexp.MustCompile(`共(\d+)页(\d+)条记录，当前显示：第\s*(\d+)\s*页`)

// CatalogPage holds a paginated catalog result.
type CatalogPage[T any] struct {
	Items        []T `json:"items"`
	PageIndex    int `json:"page_index"`
	TotalPages   int `json:"total_pages"`
	TotalRecords int `json:"total_records"`
}

// CreditDeclaration represents a credit declaration row.
type CreditDeclaration struct {
	ItemName       string            `json:"item_name"`
	CategoryMajor  string            `json:"category_major"`
	CategoryMinor  string            `json:"category_minor"`
	AwardLevel     string            `json:"award_level"`
	ReferenceScore float64           `json:"reference_score"`
	ActualScore    float64           `json:"actual_score"`
	Year           string            `json:"year"`
	Status         string            `json:"status"`
	Raw            map[string]string `json:"raw,omitempty"`
}

// CreditRecord represents a recognized innovation credit record.
type CreditRecord struct {
	ItemName       string            `json:"item_name"`
	Year           string            `json:"year"`
	CategoryMajor  string            `json:"category_major"`
	CategoryMinor  string            `json:"category_minor"`
	AwardLevel     string            `json:"award_level"`
	ReferenceScore float64           `json:"reference_score"`
	ActualScore    float64           `json:"actual_score"`
	Grade          string            `json:"grade"`
	Applicant      string            `json:"applicant"`
	ClassName      string            `json:"class_name"`
	Department     string            `json:"department"`
	Batch          string            `json:"batch"`
	Status         string            `json:"status"`
	Raw            map[string]string `json:"raw,omitempty"`
}

// CreditSummary represents the student's innovation credit summary.
type CreditSummary struct {
	StudentID    string            `json:"student_id"`
	Name         string            `json:"name"`
	Department   string            `json:"department"`
	Major        string            `json:"major"`
	ClassName    string            `json:"class_name"`
	GradeYear    string            `json:"grade_year"`
	Grade        string            `json:"grade"`
	TotalCredits float64           `json:"total_credits"`
	Raw          map[string]string `json:"raw,omitempty"`
}

// Competition represents an item in the competition catalog.
type Competition struct {
	Code          string            `json:"code"`
	Name          string            `json:"name"`
	CategoryMajor string            `json:"category_major"`
	CategoryMinor string            `json:"category_minor"`
	IsEnabled     bool              `json:"is_enabled"`
	Status        string            `json:"status"`
	Raw           map[string]string `json:"raw,omitempty"`
}

// LibraryActivity represents an item in the activity catalog.
type LibraryActivity struct {
	Name      string            `json:"name"`
	Organizer string            `json:"organizer"`
	Category  string            `json:"category"`
	Detail    string            `json:"detail"`
	Raw       map[string]string `json:"raw,omitempty"`
}

// Client is the cxcypt client.
type Client struct {
	cas  *cas.Client
	http *httpx.Client

	mu         sync.Mutex
	authorized bool
}

// NewClient creates a cxcypt Client.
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
	if _, err := c.cas.Authorize(ctx, PtCASLoginURL, c.http); err != nil {
		return err
	}

	bridgeURL := PtBaseURL + SubsystemBridgePath
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, bridgeURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Referer", PtHomeURL)
	resp, err := c.http.DoNoRedirect(req)
	if err != nil {
		return fmt.Errorf("cxcypt: subsystem bridge failed: %w", err)
	}
	_, _ = httpx.ReadBody(resp)
	ticketURL := resp.Header.Get("Location")
	if (resp.StatusCode != http.StatusMovedPermanently && resp.StatusCode != http.StatusFound) ||
		!strings.Contains(ticketURL, "authserver/access") {
		return fmt.Errorf("cxcypt: subsystem bridge did not issue access ticket (%d -> %q)", resp.StatusCode, ticketURL)
	}

	tReq, err := http.NewRequestWithContext(ctx, http.MethodGet, ticketURL, nil)
	if err != nil {
		return err
	}
	tReq.Header.Set("Referer", PtHomeURL)
	tResp, err := c.http.DoNoRedirect(tReq)
	if err != nil {
		return fmt.Errorf("cxcypt: access ticket consumption failed: %w", err)
	}
	_, _ = httpx.ReadBody(tResp)
	if tResp.StatusCode != http.StatusMovedPermanently && tResp.StatusCode != http.StatusFound {
		return fmt.Errorf("cxcypt: access ticket rejected (%d)", tResp.StatusCode)
	}

	if landing := tResp.Header.Get("Location"); landing != "" {
		base, _ := url.Parse(ticketURL)
		if rel, err := url.Parse(landing); err == nil {
			_ = c.getPageAbs(ctx, base.ResolveReference(rel).String())
		}
	}
	if err := c.getPageAbs(ctx, BaseURL+HomePath); err != nil {
		return err
	}
	c.authorized = true
	return nil
}

func (c *Client) getPageAbs(ctx context.Context, targetURL string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	_, _ = httpx.ReadBody(resp)
	if resp.StatusCode >= 400 {
		return fmt.Errorf("cxcypt: HTTP %d from %s", resp.StatusCode, targetURL)
	}
	return nil
}

func (c *Client) getPage(ctx context.Context, path string, params url.Values) (string, error) {
	u := BaseURL + path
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
		return "", fmt.Errorf("cxcypt: session expired")
	}
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("cxcypt: HTTP %d from %s", resp.StatusCode, u)
	}
	return string(b), nil
}

func (c *Client) queryTable(ctx context.Context, path string, params url.Values) (htmlx.TableData, string, error) {
	if err := c.ensureAuthorized(ctx); err != nil {
		return htmlx.TableData{}, "", err
	}
	htmlStr, err := c.getPage(ctx, path, params)
	if err != nil && strings.Contains(err.Error(), "session expired") {
		c.mu.Lock()
		c.authorized = false
		c.mu.Unlock()
		if aerr := c.ensureAuthorized(ctx); aerr != nil {
			return htmlx.TableData{}, "", aerr
		}
		htmlStr, err = c.getPage(ctx, path, params)
	}
	if err != nil {
		return htmlx.TableData{}, "", err
	}
	tables := htmlx.ParseTables(htmlStr)
	if len(tables) == 0 {
		return htmlx.TableData{}, htmlStr, nil
	}
	return tables[0], htmlStr, nil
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

func parsePager(htmlStr string) (totalPages, totalRecords, current int) {
	m := pagerRe.FindStringSubmatch(htmlStr)
	if len(m) < 4 {
		return 1, 0, 1
	}
	totalPages, _ = strconv.Atoi(m[1])
	totalRecords, _ = strconv.Atoi(m[2])
	current, _ = strconv.Atoi(m[3])
	return totalPages, totalRecords, current
}

// QueryCreditDeclarations fetches innovation credit declaration records.
func (c *Client) QueryCreditDeclarations(ctx context.Context, page int) ([]CreditDeclaration, error) {
	p := url.Values{"PageSize": {"200"}}
	if page > 0 {
		p.Set("pageIndex", fmt.Sprint(page))
	}
	tbl, _, err := c.queryTable(ctx, DeclarePath, p)
	if err != nil {
		return nil, err
	}
	cols := colMap(tbl.Headers)
	out := make([]CreditDeclaration, 0, len(tbl.Rows))
	for _, r := range tbl.Rows {
		out = append(out, CreditDeclaration{
			ItemName:       cell(r, cols, "项目名称"),
			CategoryMajor:  cell(r, cols, "认定大类"),
			CategoryMinor:  cell(r, cols, "认定小类"),
			AwardLevel:     cell(r, cols, "获奖等级或排名"),
			ReferenceScore: toFloat(cell(r, cols, "参照分值")),
			ActualScore:    toFloat(cell(r, cols, "实际分值")),
			Year:           cell(r, cols, "取得成果年份"),
			Status:         cell(r, cols, "状态"),
			Raw:            zipRaw(tbl.Headers, r),
		})
	}
	return out, nil
}

// QueryCreditRecords fetches recognized credit records.
func (c *Client) QueryCreditRecords(ctx context.Context, page int) ([]CreditRecord, error) {
	p := url.Values{"PageSize": {"200"}}
	if page > 0 {
		p.Set("pageIndex", fmt.Sprint(page))
	}
	tbl, _, err := c.queryTable(ctx, SummaryPath, p)
	if err != nil {
		return nil, err
	}
	cols := colMap(tbl.Headers)
	out := make([]CreditRecord, 0, len(tbl.Rows))
	for _, r := range tbl.Rows {
		out = append(out, CreditRecord{
			ItemName:       cell(r, cols, "项目名称"),
			Year:           cell(r, cols, "取得成果年份"),
			CategoryMajor:  cell(r, cols, "认定大类"),
			CategoryMinor:  cell(r, cols, "认定小类"),
			AwardLevel:     cell(r, cols, "获奖等级或排名"),
			ReferenceScore: toFloat(cell(r, cols, "参照分值")),
			ActualScore:    toFloat(cell(r, cols, "实际分值")),
			Grade:          cell(r, cols, "成绩"),
			Applicant:      cell(r, cols, "学分申请人"),
			ClassName:      cell(r, cols, "所属班级"),
			Department:     cell(r, cols, "所属学院"),
			Batch:          cell(r, cols, "所属批次"),
			Status:         cell(r, cols, "状态"),
			Raw:            zipRaw(tbl.Headers, r),
		})
	}
	return out, nil
}

// QueryCreditSummary fetches overall student credit summary.
func (c *Client) QueryCreditSummary(ctx context.Context) (CreditSummary, error) {
	tbl, _, err := c.queryTable(ctx, SummaryQueryPath, nil)
	if err != nil {
		return CreditSummary{}, err
	}
	if len(tbl.Rows) == 0 {
		return CreditSummary{}, fmt.Errorf("cxcypt: no summary row found")
	}
	cols := colMap(tbl.Headers)
	r := tbl.Rows[0]
	return CreditSummary{
		StudentID:    cell(r, cols, "账号"),
		Name:         cell(r, cols, "用户名"),
		Department:   cell(r, cols, "学院"),
		Major:        cell(r, cols, "专业"),
		ClassName:    cell(r, cols, "班级"),
		GradeYear:    cell(r, cols, "年级"),
		Grade:        cell(r, cols, "成绩"),
		TotalCredits: toFloat(cell(r, cols, "总学分")),
		Raw:          zipRaw(tbl.Headers, r),
	}, nil
}

// QueryCompetitions fetches competition catalog page.
func (c *Client) QueryCompetitions(ctx context.Context, page int) (CatalogPage[Competition], error) {
	if page <= 0 {
		page = 1
	}
	tbl, htmlStr, err := c.queryTable(ctx, CompetitionPath, url.Values{"pageIndex": {fmt.Sprint(page)}})
	if err != nil {
		return CatalogPage[Competition]{}, err
	}
	tp, tr, cur := parsePager(htmlStr)
	cols := colMap(tbl.Headers)
	items := make([]Competition, 0, len(tbl.Rows))
	for _, r := range tbl.Rows {
		items = append(items, Competition{
			Code:          cell(r, cols, "竞赛编码"),
			Name:          cell(r, cols, "竞赛名称"),
			CategoryMajor: cell(r, cols, "认定大类"),
			CategoryMinor: cell(r, cols, "认定小类"),
			IsEnabled:     cell(r, cols, "是否启用") == "是",
			Status:        cell(r, cols, "状态"),
			Raw:           zipRaw(tbl.Headers, r),
		})
	}
	return CatalogPage[Competition]{
		Items:        items,
		PageIndex:    cur,
		TotalPages:   tp,
		TotalRecords: tr,
	}, nil
}

// QueryActivities fetches activity catalog page.
func (c *Client) QueryActivities(ctx context.Context, page int) (CatalogPage[LibraryActivity], error) {
	if page <= 0 {
		page = 1
	}
	tbl, htmlStr, err := c.queryTable(ctx, ActivityPath, url.Values{"pageIndex": {fmt.Sprint(page)}})
	if err != nil {
		return CatalogPage[LibraryActivity]{}, err
	}
	tp, tr, cur := parsePager(htmlStr)
	cols := colMap(tbl.Headers)
	items := make([]LibraryActivity, 0, len(tbl.Rows))
	for _, r := range tbl.Rows {
		items = append(items, LibraryActivity{
			Name:      cell(r, cols, "活动名称"),
			Organizer: cell(r, cols, "举办单位"),
			Category:  cell(r, cols, "活动类别"),
			Detail:    cell(r, cols, "详情"),
			Raw:       zipRaw(tbl.Headers, r),
		})
	}
	return CatalogPage[LibraryActivity]{
		Items:        items,
		PageIndex:    cur,
		TotalPages:   tp,
		TotalRecords: tr,
	}, nil
}
