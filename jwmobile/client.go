// Package jwmobile implements YSU mobile educational administration APIs (lesson & sign-in).
package jwmobile

import (
	"bytes"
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
	BaseURL    = "https://jwxt.ysu.edu.cn"
	AuthURL    = BaseURL + "/jwmobile/auth/index"
	APIBaseURL = BaseURL + "/jwmobile/biz/v410"
)

// LessonActivity represents an interactive classroom activity (e.g. sign-in).
type LessonActivity struct {
	ActivityID string         `json:"activity_id"`
	Type       string         `json:"type"`
	Title      string         `json:"title"`
	Status     int            `json:"status"`
	SignType   string         `json:"sign_type"`
	SignClazz  string         `json:"sign_clazz"`
	Raw        map[string]any `json:"raw,omitempty"`
}

// CurrentLesson holds the currently active lesson and its activities.
type CurrentLesson struct {
	CourseID   string           `json:"course_id"`
	CourseName string           `json:"course_name"`
	Activities []LessonActivity `json:"activities"`
	Raw        map[string]any   `json:"raw,omitempty"`
}

// SigninDetail holds sign-in activity metadata.
type SigninDetail struct {
	ActivityID string         `json:"activity_id"`
	SigninType int            `json:"signin_type"`
	Title      string         `json:"title"`
	StartTime  string         `json:"start_time"`
	EndTime    string         `json:"end_time"`
	Raw        map[string]any `json:"raw,omitempty"`
}

// SigninStatus holds student sign-in status.
type SigninStatus struct {
	SignStatus int            `json:"sign_status"`
	SignOrder  int            `json:"sign_order"`
	SigninType int            `json:"signin_type"`
	SignTime   string         `json:"sign_time"`
	Raw        map[string]any `json:"raw,omitempty"`
}

// Client is the jwmobile client.
type Client struct {
	cas  *cas.Client
	http *httpx.Client

	authMu     sync.Mutex
	authorized bool
}

// NewClient creates a jwmobile Client.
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
	c.authMu.Lock()
	defer c.authMu.Unlock()
	if c.authorized {
		return nil
	}
	stURL := fmt.Sprintf("%s?service=%s", cas.AuthLoginURL, url.QueryEscape(AuthURL))
	// Authorize via CAS onto c.http
	if _, err := c.cas.Authorize(ctx, AuthURL, c.http); err != nil {
		_ = stURL
		return err
	}
	c.authorized = true
	return nil
}

func (c *Client) postJSON(ctx context.Context, path string, payload any) (map[string]any, error) {
	if err := c.ensureAuthorized(ctx); err != nil {
		return nil, err
	}
	var bodyBytes []byte
	if payload != nil {
		var err error
		bodyBytes, err = json.Marshal(payload)
		if err != nil {
			return nil, err
		}
	} else {
		bodyBytes = []byte("{}")
	}
	u := APIBaseURL + "/" + strings.TrimPrefix(path, "/")
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	respBody, err := httpx.ReadBody(resp)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		c.authMu.Lock()
		c.authorized = false
		c.authMu.Unlock()
		return nil, fmt.Errorf("jwmobile: unauthorized (%d)", resp.StatusCode)
	}
	var out map[string]any
	if err := json.Unmarshal(respBody, &out); err != nil {
		return nil, fmt.Errorf("jwmobile: non-JSON response from %s", u)
	}
	return out, nil
}

// QueryCurrentLesson fetches current active lessons and activities.
func (c *Client) QueryCurrentLesson(ctx context.Context) ([]CurrentLesson, error) {
	res, err := c.postJSON(ctx, "lesson/queryCurrentLesson", map[string]any{})
	if err != nil {
		return nil, err
	}
	dataList, _ := res["data"].([]any)
	out := make([]CurrentLesson, 0, len(dataList))
	for _, item := range dataList {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		var acts []LessonActivity
		if rawActs, ok := m["activityList"].([]any); ok {
			for _, a := range rawActs {
				if am, ok := a.(map[string]any); ok {
					acts = append(acts, LessonActivity{
						ActivityID: fmt.Sprint(am["id"]),
						Type:       fmt.Sprint(am["type"]),
						Title:      fmt.Sprint(am["title"]),
						Raw:        am,
					})
				}
			}
		}
		out = append(out, CurrentLesson{
			CourseID:   fmt.Sprint(m["courseId"]),
			CourseName: fmt.Sprint(m["courseName"]),
			Activities: acts,
			Raw:        m,
		})
	}
	return out, nil
}

// QuerySigninDetail fetches sign-in activity detail.
func (c *Client) QuerySigninDetail(ctx context.Context, activityID string) (SigninDetail, error) {
	res, err := c.postJSON(ctx, "signin/detail", map[string]any{"id": activityID})
	if err != nil {
		return SigninDetail{}, err
	}
	data, _ := res["data"].(map[string]any)
	return SigninDetail{
		ActivityID: activityID,
		Title:      fmt.Sprint(data["title"]),
		Raw:        data,
	}, nil
}

// QuerySigninStatus fetches the student's sign-in status for activityID.
func (c *Client) QuerySigninStatus(ctx context.Context, activityID string) (SigninStatus, error) {
	res, err := c.postJSON(ctx, "signin/querySigninDetail", map[string]any{"signinId": activityID})
	if err != nil {
		return SigninStatus{}, err
	}
	data, _ := res["data"].(map[string]any)
	return SigninStatus{
		SignTime: fmt.Sprint(data["signTime"]),
		Raw:      data,
	}, nil
}

// Sign submits a student sign-in request.
func (c *Client) Sign(ctx context.Context, payload map[string]any) (map[string]any, error) {
	return c.postJSON(ctx, "signin/sign", payload)
}
