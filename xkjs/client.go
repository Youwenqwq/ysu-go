// Package xkjs implements YSU innovation competition management (创新创业竞赛管理系统) queries.
package xkjs

import (
	"context"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/Youwenqwq/ysu-go/cas"
	"github.com/Youwenqwq/ysu-go/internal/httpx"
)

const (
	PtBaseURL           = "https://cxcypt.ysu.edu.cn/ysu_pt"
	PtCASLoginURL       = PtBaseURL + "/UnifiedAuth/CASLogin"
	SubsystemBridgePath = "/System/Platform/AccessSubsystem/e309020b-113b-405a-8489-62910994b2a7"
	PtHomeURL           = PtBaseURL + "/System/Home/Index"

	BaseURL           = "https://cxcypt.ysu.edu.cn/ysu_xkjs"
	LoginPath         = "/System/User/Login"
	HomePath          = "/System/Home/Index"
	SearchStudentPath = "/CompetitionStudent/Apply/SearchStudentPageList"
	SearchTeacherPath = "/CompetitionStudent/Apply/SearchTeacherPageList"
)

var (
	pagerRe   = regexp.MustCompile(`共(\d+)页(\d+)条记录，当前显示：第\s*(\d+)\s*页`)
	rowRe     = regexp.MustCompile(`(?is)<tr\b([^>]*)>(.*?)</tr>`)
	rowIDRe   = regexp.MustCompile(`id="choose-teacher-([0-9a-fA-F-]{36})"`)
	rowUserRe = regexp.MustCompile(`data-value="([^"]*)"`)
	cellRe    = regexp.MustCompile(`(?s)data-name="([^"]+)"[^>]*data-value="([^"]*)"`)
	modeRe    = regexp.MustCompile(`data-command="choose"[^>]*data-mode="([^"]+)"`)
)

// Page holds a paginated search result.
type Page[T any] struct {
	Items        []T `json:"items"`
	PageCount    int `json:"page_count"`
	TotalRecords int `json:"total_records"`
	PageIndex    int `json:"page_index"`
}

// Student represents a student row returned by SearchStudents.
type Student struct {
	UserID   string            `json:"user_id"`
	Name     string            `json:"name"`
	Account  string            `json:"account"`
	College  string            `json:"college"`
	Major    string            `json:"major"`
	Selected bool              `json:"selected"`
	RowID    string            `json:"row_id,omitempty"`
	Cells    map[string]string `json:"cells,omitempty"`
}

// Teacher represents a teacher row returned by SearchTeachers.
type Teacher struct {
	UserID   string            `json:"user_id"`
	Name     string            `json:"name"`
	Account  string            `json:"account"`
	College  string            `json:"college"`
	Selected bool              `json:"selected"`
	RowID    string            `json:"row_id,omitempty"`
	Cells    map[string]string `json:"cells,omitempty"`
}

// StudentQuery filters student search results.
type StudentQuery struct {
	Name        string
	Account     string
	CollegeCode string
	MajorCode   string
	Grade       string
	PageIndex   int
}

// TeacherQuery filters teacher search results.
type TeacherQuery struct {
	Name        string
	Account     string
	CollegeCode string
	PageIndex   int
}

// Client is the xkjs client.
type Client struct {
	cas  *cas.Client
	http *httpx.Client

	mu         sync.Mutex
	authorized bool
}

// NewClient creates an xkjs Client.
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
		return fmt.Errorf("xkjs: subsystem bridge failed: %w", err)
	}
	_, _ = httpx.ReadBody(resp)
	ticketURL := resp.Header.Get("Location")
	if (resp.StatusCode != http.StatusMovedPermanently && resp.StatusCode != http.StatusFound) ||
		!strings.Contains(ticketURL, "authserver/access") {
		return fmt.Errorf("xkjs: subsystem bridge did not issue access ticket (%d -> %q)", resp.StatusCode, ticketURL)
	}

	tReq, err := http.NewRequestWithContext(ctx, http.MethodGet, ticketURL, nil)
	if err != nil {
		return err
	}
	tReq.Header.Set("Referer", PtHomeURL)
	tResp, err := c.http.DoNoRedirect(tReq)
	if err != nil {
		return fmt.Errorf("xkjs: access ticket consumption failed: %w", err)
	}
	_, _ = httpx.ReadBody(tResp)
	if tResp.StatusCode != http.StatusMovedPermanently && tResp.StatusCode != http.StatusFound {
		return fmt.Errorf("xkjs: access ticket rejected (%d)", tResp.StatusCode)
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
		return fmt.Errorf("xkjs: HTTP %d from %s", resp.StatusCode, targetURL)
	}
	return nil
}

func (c *Client) postFragment(ctx context.Context, path string, form url.Values) (string, error) {
	u := BaseURL + path
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=UTF-8")
	req.Header.Set("X-Requested-With", "XMLHttpRequest")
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
		return "", fmt.Errorf("xkjs: session expired")
	}
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("xkjs: HTTP %d from %s", resp.StatusCode, u)
	}
	return string(b), nil
}

func (c *Client) postWithReauth(ctx context.Context, path string, form url.Values) (string, error) {
	if err := c.ensureAuthorized(ctx); err != nil {
		return "", err
	}
	out, err := c.postFragment(ctx, path, form)
	if err != nil && strings.Contains(err.Error(), "session expired") {
		c.mu.Lock()
		c.authorized = false
		c.mu.Unlock()
		if aerr := c.ensureAuthorized(ctx); aerr != nil {
			return "", aerr
		}
		return c.postFragment(ctx, path, form)
	}
	return out, err
}

func parsePager(htmlStr string) (pageCount, totalRecords, pageIndex int) {
	m := pagerRe.FindStringSubmatch(htmlStr)
	if len(m) < 4 {
		return 0, 0, 1
	}
	pageCount, _ = strconv.Atoi(m[1])
	totalRecords, _ = strconv.Atoi(m[2])
	pageIndex, _ = strconv.Atoi(m[3])
	return pageCount, totalRecords, pageIndex
}

type parsedRow struct {
	cells    map[string]string
	rowID    string
	selected bool
}

func parseRows(htmlStr string) []parsedRow {
	matches := rowRe.FindAllStringSubmatch(htmlStr, -1)
	rows := make([]parsedRow, 0, len(matches))
	for _, m := range matches {
		attrs, body := m[1], m[2]
		cells := make(map[string]string)
		for _, cm := range cellRe.FindAllStringSubmatch(body, -1) {
			cells[cm[1]] = html.UnescapeString(cm[2])
		}
		if len(cells) == 0 {
			continue
		}
		if _, ok := cells["UserID"]; !ok {
			if um := rowUserRe.FindStringSubmatch(attrs); len(um) > 1 {
				cells["UserID"] = html.UnescapeString(um[1])
			}
		}
		rowID := ""
		if im := rowIDRe.FindStringSubmatch(attrs); len(im) > 1 {
			rowID = im[1]
		}
		mm := modeRe.FindStringSubmatch(body)
		selected := len(mm) > 1 && mm[1] == "remove"
		rows = append(rows, parsedRow{
			cells:    cells,
			rowID:    rowID,
			selected: selected,
		})
	}
	return rows
}

// SearchStudents searches students for competition registration.
func (c *Client) SearchStudents(ctx context.Context, q StudentQuery) (Page[Student], error) {
	pageIdx := q.PageIndex
	if pageIdx <= 0 {
		pageIdx = 1
	}
	form := url.Values{
		"PageIndex":        {strconv.Itoa(pageIdx)},
		"XueYuanCode":      {q.CollegeCode},
		"ZhuanYeCode":      {q.MajorCode},
		"UserName":         {q.Name},
		"UserAccount":      {q.Account},
		"Grade":            {q.Grade},
		"X-Requested-With": {"XMLHttpRequest"},
	}
	frag, err := c.postWithReauth(ctx, SearchStudentPath, form)
	if err != nil {
		return Page[Student]{}, err
	}
	pc, total, cur := parsePager(frag)
	parsed := parseRows(frag)
	items := make([]Student, 0, len(parsed))
	for _, r := range parsed {
		items = append(items, Student{
			UserID:   r.cells["UserID"],
			Name:     r.cells["UserName"],
			Account:  r.cells["UserAccount"],
			College:  r.cells["XueYuanName"],
			Major:    r.cells["ZhuanYeName"],
			Selected: r.selected,
			RowID:    r.rowID,
			Cells:    r.cells,
		})
	}
	return Page[Student]{
		Items:        items,
		PageCount:    pc,
		TotalRecords: total,
		PageIndex:    cur,
	}, nil
}

// SearchTeachers searches teachers for competition advisor selection.
func (c *Client) SearchTeachers(ctx context.Context, q TeacherQuery) (Page[Teacher], error) {
	pageIdx := q.PageIndex
	if pageIdx <= 0 {
		pageIdx = 1
	}
	form := url.Values{
		"PageIndex":        {strconv.Itoa(pageIdx)},
		"XueYuanCode":      {q.CollegeCode},
		"UserName":         {q.Name},
		"UserAccount":      {q.Account},
		"X-Requested-With": {"XMLHttpRequest"},
	}
	frag, err := c.postWithReauth(ctx, SearchTeacherPath, form)
	if err != nil {
		return Page[Teacher]{}, err
	}
	pc, total, cur := parsePager(frag)
	parsed := parseRows(frag)
	items := make([]Teacher, 0, len(parsed))
	for _, r := range parsed {
		items = append(items, Teacher{
			UserID:   r.cells["UserID"],
			Name:     r.cells["UserName"],
			Account:  r.cells["UserAccount"],
			College:  r.cells["XueYuanName"],
			Selected: r.selected,
			RowID:    r.rowID,
			Cells:    r.cells,
		})
	}
	return Page[Teacher]{
		Items:        items,
		PageCount:    pc,
		TotalRecords: total,
		PageIndex:    cur,
	}, nil
}
