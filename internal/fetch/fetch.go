// Package fetch gets pages for the sources, politely: one request at a
// time per site, a pause between, at most a day's cap of requests per
// site, and when a site says no (403, 429, 503, a challenge page) it is
// left alone: the refusal is kept on disk per host (Retry-After honoured,
// repeats doubling), shared by every sync and the TUI, and nothing is
// sent to that host until it ends. A refusal is never answered by asking
// again another way (another client, a headless browser): that's how a
// machine gets banned.
package fetch

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

// UA says who is asking, honestly: nearby, and where to read about it.
const UA = "nearby/1.0 (+https://github.com/lcommit/nearby; events near you, read politely)"

// Client is what sources fetch with.
type Client struct {
	HTTP  *http.Client
	Pause time.Duration
	// Slow are sites that want more time between requests than Pause.
	Slow map[string]time.Duration

	mu   sync.Mutex
	last map[string]time.Time
	host map[string]*sync.Mutex
	Log  func(format string, a ...any)
}

func (c *Client) debug(format string, a ...any) {
	if c.Log != nil && os.Getenv("NEARBY_DEBUG") != "" {
		c.Log(format, a...)
	}
}

// New is a client with the polite defaults.
func New() *Client {
	return &Client{HTTP: &http.Client{Timeout: 25 * time.Second}, Pause: 1500 * time.Millisecond, Slow: slow,
		last: map[string]time.Time{}, host: map[string]*sync.Mutex{}}
}

// Blocked is a site saying no to plain requests.
type Blocked struct {
	Status int
	Why    string // when the status alone doesn't say it
}

func (b Blocked) Error() string {
	if b.Why != "" {
		return "blocked: " + b.Why
	}
	return fmt.Sprintf("blocked (%d)", b.Status)
}

// IsBlocked says whether err is (or wraps) a site saying no.
func IsBlocked(err error) bool {
	var b Blocked
	return errors.As(err, &b)
}

// slow are the sites New gives a longer pause.
var slow = map[string]time.Duration{"www.eventbrite.com": 5 * time.Second}

func (c *Client) wait(u string) func() {
	h := hostOf(u)
	c.mu.Lock()
	m := c.host[h]
	if m == nil {
		m = &sync.Mutex{}
		c.host[h] = m
	}
	c.mu.Unlock()
	m.Lock()
	c.mu.Lock()
	pause := c.Pause
	if s, ok := c.Slow[h]; ok && s > pause {
		pause = s
	}
	d := pause - time.Since(c.last[h])
	c.mu.Unlock()
	if d > 0 {
		time.Sleep(d)
	}
	return func() {
		c.mu.Lock()
		c.last[h] = time.Now()
		c.mu.Unlock()
		m.Unlock()
	}
}

// Get returns a page's body over plain HTTP.
func (c *Client) Get(u string, accept string) ([]byte, error) {
	req, err := http.NewRequest("GET", u, nil)
	if err != nil {
		return nil, err
	}
	if accept == "" {
		accept = "text/html,application/xhtml+xml"
	}
	req.Header.Set("Accept", accept)
	return c.do(req)
}

// PostJSON posts body as JSON with the extra headers given and decodes the
// answer into v: for the APIs a site's own pages call (Meetup's GraphQL).
func (c *Client) PostJSON(u string, body any, hdr map[string]string, v any) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequest("POST", u, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	for k, x := range hdr {
		req.Header.Set(k, x)
	}
	out, err := c.do(req)
	if err != nil {
		return err
	}
	return json.Unmarshal(out, v)
}

// do sends req politely (one at a time per site, with a pause) and reads
// the answer, telling a site saying no from other failures.
func (c *Client) do(req *http.Request) ([]byte, error) {
	u := req.URL.String()
	h := hostOf(u)
	if until, why, ok := resting(h, time.Now()); ok {
		return nil, Blocked{Why: fmt.Sprintf("%s said no (%s); resting until %s", h, why, until.Local().Format("Mon 3:04pm"))}
	}
	if n, ok := spend(h, time.Now()); !ok {
		return nil, Blocked{Why: fmt.Sprintf("%s: today's %d requests are used up; more tomorrow", h, n)}
	}
	done := c.wait(u)
	defer done()
	req.Header.Set("User-Agent", UA)
	req.Header.Set("Accept-Language", "en-US,en;q=0.9")
	req.Header.Set("Accept-Encoding", "gzip")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var r io.Reader = resp.Body
	if resp.Header.Get("Content-Encoding") == "gzip" {
		if gz, err := gzip.NewReader(resp.Body); err == nil {
			r = gz
		}
	}
	b, err := io.ReadAll(io.LimitReader(r, 20<<20))
	if err != nil {
		return nil, err
	}
	switch {
	case resp.StatusCode == 403 || resp.StatusCode == 429 || resp.StatusCode == 503:
		refused(h, resp.Status, resp.Header.Get("Retry-After"), time.Now())
		return b, Blocked{Status: resp.StatusCode}
	case resp.StatusCode >= 400:
		return b, fmt.Errorf("%s: %s", u, resp.Status)
	}
	if looksLikeChallenge(b) {
		refused(h, "challenge page", resp.Header.Get("Retry-After"), time.Now())
		return b, Blocked{Status: resp.StatusCode}
	}
	answered(h)
	return b, nil
}

// Page gets a page over plain HTTP. A site saying no is a Blocked error,
// never a retry.
func (c *Client) Page(u string) (string, error) {
	t0 := time.Now()
	b, err := c.Get(u, "")
	c.debug("get %s: %v in %s", u, err, time.Since(t0).Round(time.Millisecond))
	return string(b), err
}

func hostOf(u string) string {
	if p, err := url.Parse(u); err == nil {
		return p.Host
	}
	return u
}

// JSON gets u and decodes it into v.
func (c *Client) JSON(u string, v any) error {
	b, err := c.Get(u, "application/json")
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

func looksLikeChallenge(b []byte) bool {
	if len(b) > 60000 {
		return false
	}
	s := strings.ToLower(string(b))
	return strings.Contains(s, "cf-challenge") || strings.Contains(s, "just a moment...") || strings.Contains(s, "captcha-delivery") || strings.Contains(s, "px-captcha")
}
