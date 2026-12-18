package fetch

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// A host's refusal, kept on disk so the next sync (an hour on, or the
// TUI meanwhile) doesn't ask again: the first is an hour, each one after
// doubles it, up to two days; Retry-After, when longer, wins.
type rest struct {
	Until   time.Time `json:"until"`
	Why     string    `json:"why"`
	Strikes int       `json:"strikes"`
	// Day and Sent count the requests sent to the host on that day
	// (local date), for the daily cap.
	Day  string `json:"day,omitempty"`
	Sent int    `json:"sent,omitempty"`
}

// DailyCap is how many requests one host gets a day at most;
// SlowDailyCap for the touchy ones (the hosts in Slow).
var (
	DailyCap     = 400
	SlowDailyCap = 60
)

// spend counts one request to host today, if the day's cap allows it; it
// gives back the cap.
func spend(host string, now time.Time) (int, bool) {
	limit := DailyCap
	if _, ok := slow[host]; ok {
		limit = SlowDailyCap
	}
	restMu.Lock()
	defer restMu.Unlock()
	r := loadRest(host)
	day := now.Format("2006-01-02")
	if r.Day != day {
		r.Day, r.Sent = day, 0
	}
	if r.Sent >= limit {
		return limit, false
	}
	r.Sent++
	saveRest(host, r)
	return limit, true
}

var restMu sync.Mutex

// RestDir is where refusals and the day's counts are kept, per host:
// $NEARBY_NET_DIR, else net/ in nearby's data folder ($NEARBY_DATA, else
// $XDG_DATA_HOME/nearby, else ~/.local/share/nearby).
func RestDir() string {
	if d := os.Getenv("NEARBY_NET_DIR"); d != "" {
		return d
	}
	if d := os.Getenv("NEARBY_DATA"); d != "" {
		return filepath.Join(d, "net")
	}
	base := os.Getenv("XDG_DATA_HOME")
	if base == "" {
		h, _ := os.UserHomeDir()
		base = filepath.Join(h, ".local", "share")
	}
	return filepath.Join(base, "nearby", "net")
}

func restFile(host string) string {
	return filepath.Join(RestDir(), strings.NewReplacer("/", "_", ":", "_").Replace(host)+".json")
}

func loadRest(host string) rest {
	var r rest
	if b, err := os.ReadFile(restFile(host)); err == nil {
		json.Unmarshal(b, &r)
	}
	return r
}

func saveRest(host string, r rest) {
	os.MkdirAll(RestDir(), 0o755)
	b, _ := json.MarshalIndent(r, "", "  ")
	tmp := restFile(host) + ".tmp"
	if os.WriteFile(tmp, b, 0o644) == nil {
		os.Rename(tmp, restFile(host))
	}
}

// Resting says whether host said no and its rest hasn't ended (for
// clients that don't fetch through a Client: the geocoder).
func Resting(host string, now time.Time) (time.Time, string, bool) { return resting(host, now) }

// Refused records a no from host (see Resting).
func Refused(host, why, retryAfter string, now time.Time) { refused(host, why, retryAfter, now) }

// resting: the host said no and its rest hasn't ended.
func resting(host string, now time.Time) (time.Time, string, bool) {
	restMu.Lock()
	defer restMu.Unlock()
	r := loadRest(host)
	return r.Until, r.Why, r.Until.After(now)
}

// refused records a no from host.
func refused(host, why, retryAfter string, now time.Time) {
	restMu.Lock()
	defer restMu.Unlock()
	r := loadRest(host)
	r.Strikes++
	d := min(time.Hour<<min(r.Strikes-1, 6), 48*time.Hour)
	if ra := parseRetryAfter(retryAfter, now); ra > d {
		d = ra
	}
	r.Until, r.Why = now.Add(d), why
	saveRest(host, r)
}

// answered: host gave a real page; its strikes start over.
func answered(host string) {
	restMu.Lock()
	defer restMu.Unlock()
	if r := loadRest(host); r.Strikes > 0 {
		r.Strikes, r.Until, r.Why = 0, time.Time{}, ""
		saveRest(host, r)
	}
}

func parseRetryAfter(v string, now time.Time) time.Duration {
	v = strings.TrimSpace(v)
	if n, err := strconv.Atoi(v); err == nil {
		return time.Duration(n) * time.Second
	}
	if t, err := http.ParseTime(v); err == nil {
		return t.Sub(now)
	}
	return 0
}

// Rests lists the hosts resting now, for nearby to show.
func Rests(now time.Time) map[string]time.Time {
	out := map[string]time.Time{}
	ents, _ := os.ReadDir(RestDir())
	for _, e := range ents {
		if !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		var r rest
		if b, err := os.ReadFile(filepath.Join(RestDir(), e.Name())); err == nil && json.Unmarshal(b, &r) == nil && r.Until.After(now) {
			out[strings.TrimSuffix(e.Name(), ".json")] = r.Until
		}
	}
	return out
}
