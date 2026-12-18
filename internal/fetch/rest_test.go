package fetch

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func server(t *testing.T, code int, hdr ...string) (*atomic.Int32, string) {
	t.Helper()
	t.Setenv("NEARBY_NET_DIR", t.TempDir())
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		for i := 0; i+1 < len(hdr); i += 2 {
			w.Header().Set(hdr[i], hdr[i+1])
		}
		w.WriteHeader(code)
		w.Write([]byte("<html>no</html>"))
	}))
	t.Cleanup(srv.Close)
	return &n, srv.URL
}

func quick() *Client {
	c := New()
	c.Pause = 0
	return c
}

// A block is remembered on disk: the next sync (a new Client) sends nothing.
func TestBlockRememberedAcrossSyncs(t *testing.T) {
	for _, code := range []int{403, 429, 503} {
		n, u := server(t, code)
		if _, err := quick().Page(u + "/a"); !IsBlocked(err) {
			t.Fatalf("%d: want Blocked, got %v", code, err)
		}
		for range 5 {
			if _, err := quick().Page(u + "/b"); !IsBlocked(err) {
				t.Fatalf("%d: a resting host must answer Blocked, got %v", code, err)
			}
		}
		if n.Load() != 1 {
			t.Fatalf("%d: sent %d requests; after a block only the first may go out", code, n.Load())
		}
	}
}

func TestRetryAfterSetsTheRest(t *testing.T) {
	_, u := server(t, 429, "Retry-After", "86400")
	quick().Page(u)
	for _, until := range Rests(time.Now()) {
		if time.Until(until) < 23*time.Hour {
			t.Fatalf("rest ends %s; Retry-After asked for a day", until)
		}
		return
	}
	t.Fatal("no rest recorded")
}

func TestRestsGrowWithEachBlock(t *testing.T) {
	t.Setenv("NEARBY_NET_DIR", t.TempDir())
	now := time.Now()
	var last time.Duration
	for i := range 4 {
		refused("h.test", "403", "", now)
		r := loadRest("h.test")
		if d := r.Until.Sub(now); i > 0 && d <= last {
			t.Fatalf("block %d: rest %s not longer than %s", i+1, d, last)
		} else {
			last = d
		}
	}
	answered("h.test")
	if loadRest("h.test").Strikes != 0 {
		t.Fatal("a real answer should start the strikes over")
	}
}

func TestOKPagesPassAndDontRest(t *testing.T) {
	n, u := server(t, 200)
	for range 3 {
		if _, err := quick().Page(u); err != nil {
			t.Fatal(err)
		}
	}
	if n.Load() != 3 || len(Rests(time.Now())) != 0 {
		t.Fatal("ok pages must not rest the host")
	}
}

// Each host gets a day's cap of requests; past it nothing is sent until
// the next day, and the cap is shared by every client (it's on disk).
func TestDailyCap(t *testing.T) {
	n, u := server(t, 200)
	old := DailyCap
	DailyCap = 3
	t.Cleanup(func() { DailyCap = old })
	for i := range 5 {
		_, err := quick().Page(u)
		if i < 3 && err != nil {
			t.Fatalf("request %d: %v", i+1, err)
		}
		if i >= 3 && !IsBlocked(err) {
			t.Fatalf("request %d past the cap: want Blocked, got %v", i+1, err)
		}
	}
	if n.Load() != 3 {
		t.Fatalf("sent %d, want 3", n.Load())
	}
	if _, ok := spend("h.test", time.Now().AddDate(0, 0, 1)); !ok {
		t.Fatal("a new day should start a new count")
	}
}

func TestHonestUserAgent(t *testing.T) {
	t.Setenv("NEARBY_NET_DIR", t.TempDir())
	var ua string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { ua = r.Header.Get("User-Agent") }))
	t.Cleanup(srv.Close)
	quick().Page(srv.URL)
	if !strings.HasPrefix(ua, "nearby/") || !strings.Contains(ua, "github.com/lcommit/nearby") {
		t.Fatalf("User-Agent %q", ua)
	}
}
