// Package httpx provides an HTTP client wrapper with realistic browser headers,
// configurable request pacing, and a serializable cookie jar.
package httpx

import (
	"crypto/rand"
	"encoding/binary"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"sync"
	"time"
)

const DefaultUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

// CookieEntry represents a serializable HTTP cookie with full domain and path metadata.
type CookieEntry struct {
	Name    string `json:"name"`
	Value   string `json:"value"`
	Domain  string `json:"domain"`
	Path    string `json:"path"`
	Secure  bool   `json:"secure,omitempty"`
	Expires int64  `json:"expires,omitempty"`
}

// Jar wraps http/cookiejar.Jar and tracks known URLs/domains so cookies can be
// inspected and serialized across paths.
type Jar struct {
	mu      sync.RWMutex
	inner   *cookiejar.Jar
	entries map[string]CookieEntry // key: domain|path|name
}

// NewJar creates an empty serializable cookie jar.
func NewJar() *Jar {
	inner, _ := cookiejar.New(nil)
	return &Jar{
		inner:   inner,
		entries: make(map[string]CookieEntry),
	}
}

func cookieKey(domain, path, name string) string {
	if path == "" {
		path = "/"
	}
	return strings.ToLower(domain) + "|" + path + "|" + name
}

// SetCookies implements http.CookieJar.
func (j *Jar) SetCookies(u *url.URL, cookies []*http.Cookie) {
	j.inner.SetCookies(u, cookies)
	j.mu.Lock()
	defer j.mu.Unlock()
	for _, c := range cookies {
		domain := strings.TrimPrefix(c.Domain, ".")
		if domain == "" && u != nil {
			domain = u.Hostname()
		}
		path := c.Path
		if path == "" {
			path = "/"
		}
		key := cookieKey(domain, path, c.Name)
		if c.MaxAge < 0 || (!c.Expires.IsZero() && c.Expires.Before(time.Now())) {
			delete(j.entries, key)
			continue
		}
		var exp int64
		if !c.Expires.IsZero() {
			exp = c.Expires.Unix()
		}
		j.entries[key] = CookieEntry{
			Name:    c.Name,
			Value:   c.Value,
			Domain:  domain,
			Path:    path,
			Secure:  c.Secure,
			Expires: exp,
		}
	}
}

// Cookies implements http.CookieJar.
func (j *Jar) Cookies(u *url.URL) []*http.Cookie {
	return j.inner.Cookies(u)
}

// All returns a snapshot of all tracked cookies.
func (j *Jar) All() []CookieEntry {
	j.mu.RLock()
	defer j.mu.RUnlock()
	out := make([]CookieEntry, 0, len(j.entries))
	for _, e := range j.entries {
		out = append(out, e)
	}
	return out
}

// Install writes cookie entries into the jar.
func (j *Jar) Install(entries []CookieEntry) {
	for _, e := range entries {
		scheme := "https"
		if !e.Secure && strings.HasPrefix(e.Domain, "202.") {
			scheme = "http"
		}
		path := e.Path
		if path == "" {
			path = "/"
		}
		u := &url.URL{
			Scheme: scheme,
			Host:   e.Domain,
			Path:   path,
		}
		var expires time.Time
		if e.Expires > 0 {
			expires = time.Unix(e.Expires, 0)
		}
		c := &http.Cookie{
			Name:    e.Name,
			Value:   e.Value,
			Domain:  e.Domain,
			Path:    path,
			Secure:  e.Secure,
			Expires: expires,
		}
		j.SetCookies(u, []*http.Cookie{c})
	}
}

// ClearDomain removes all tracked cookies whose domain contains substr and rebuilds
// the underlying standard jar for remaining entries.
func (j *Jar) ClearDomain(substr string) {
	j.mu.Lock()
	remaining := make([]CookieEntry, 0, len(j.entries))
	for k, e := range j.entries {
		if strings.Contains(strings.ToLower(e.Domain), strings.ToLower(substr)) {
			delete(j.entries, k)
			continue
		}
		remaining = append(remaining, e)
	}
	inner, _ := cookiejar.New(nil)
	j.inner = inner
	j.entries = make(map[string]CookieEntry, len(remaining))
	j.mu.Unlock()
	j.Install(remaining)
}

// ClearName removes all cookies matching name.
func (j *Jar) ClearName(name string) {
	j.mu.Lock()
	remaining := make([]CookieEntry, 0, len(j.entries))
	for k, e := range j.entries {
		if e.Name == name {
			delete(j.entries, k)
			continue
		}
		remaining = append(remaining, e)
	}
	inner, _ := cookiejar.New(nil)
	j.inner = inner
	j.entries = make(map[string]CookieEntry, len(remaining))
	j.mu.Unlock()
	j.Install(remaining)
}

// Client wraps an http.Client with default browser headers and optional pacing.
type Client struct {
	HTTP       *http.Client
	NoRedirect *http.Client
	Jar        *Jar
	UserAgent  string

	paceMu   sync.Mutex
	minDelay time.Duration
	lastReq  time.Time
}

// Option configures a Client.
type Option func(*Client)

// WithMinDelay sets the minimum interval between consecutive requests to reduce WAF throttling.
func WithMinDelay(d time.Duration) Option {
	return func(c *Client) { c.minDelay = d }
}

// WithTimeout sets HTTP request timeout.
func WithTimeout(d time.Duration) Option {
	return func(c *Client) {
		c.HTTP.Timeout = d
		c.NoRedirect.Timeout = d
	}
}

// WithTransport sets a custom http.RoundTripper (useful for TLS fingerprint clients or tests).
func WithTransport(rt http.RoundTripper) Option {
	return func(c *Client) {
		c.HTTP.Transport = rt
		c.NoRedirect.Transport = rt
	}
}

// WithUserAgent overrides the default desktop User-Agent header.
func WithUserAgent(ua string) Option {
	return func(c *Client) {
		if ua != "" {
			c.UserAgent = ua
		}
	}
}

// NewClient constructs a Client with browser-like headers and a serializable jar.
func NewClient(opts ...Option) *Client {
	jar := NewJar()
	c := &Client{
		Jar:       jar,
		UserAgent: DefaultUserAgent,
		minDelay:  100 * time.Millisecond,
		HTTP: &http.Client{
			Jar:     jar,
			Timeout: 30 * time.Second,
		},
		NoRedirect: &http.Client{
			Jar:     jar,
			Timeout: 30 * time.Second,
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
	for _, opt := range opts {
		opt(c)
	}
	return c
}

func (c *Client) pace() {
	if c.minDelay <= 0 {
		return
	}
	c.paceMu.Lock()
	defer c.paceMu.Unlock()
	if !c.lastReq.IsZero() {
		jitter := jitterDuration(c.minDelay / 2)
		target := c.lastReq.Add(c.minDelay + jitter)
		if wait := time.Until(target); wait > 0 {
			time.Sleep(wait)
		}
	}
	c.lastReq = time.Now()
}

func jitterDuration(max time.Duration) time.Duration {
	if max <= 0 {
		return 0
	}
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return 0
	}
	n := binary.LittleEndian.Uint64(b[:]) % uint64(max)
	return time.Duration(n)
}

func (c *Client) applyDefaults(req *http.Request) {
	if req.Header.Get("User-Agent") == "" {
		req.Header.Set("User-Agent", c.UserAgent)
	}
	if req.Header.Get("Accept-Language") == "" {
		req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
	}
	if req.Header.Get("Accept") == "" {
		req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	}
}

// Do executes req using the auto-redirect client.
func (c *Client) Do(req *http.Request) (*http.Response, error) {
	c.pace()
	c.applyDefaults(req)
	return c.HTTP.Do(req)
}

// DoNoRedirect executes req without following 3xx redirects.
func (c *Client) DoNoRedirect(req *http.Request) (*http.Response, error) {
	c.pace()
	c.applyDefaults(req)
	return c.NoRedirect.Do(req)
}

// ReadBody reads and closes resp.Body.
func ReadBody(resp *http.Response) ([]byte, error) {
	if resp == nil || resp.Body == nil {
		return nil, nil
	}
	defer resp.Body.Close()
	return io.ReadAll(resp.Body)
}
