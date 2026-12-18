// Package geocode puts events without a point on the map, from their own
// address or venue, with OpenStreetMap Nominatim, within its usage policy
// (operations.osmfoundation.org/policies/nominatim): at most one request a
// second, an honest User-Agent naming the app (nothing about who runs it),
// every answer cached for good, so an address is asked about once ever,
// and a refusal (403, 429) remembered on disk like any site's (fetch).
//
// Only the event's own text is sent: its address, or its venue and area.
// Never where you are, your city or your areas: answers are judged here,
// against your areas, instead (the first of up to five answers inside the
// radius wins).
//
// Each answer says how exact it is: a house or a building is a point
// (ApproxKm 0); a street, a park, a neighbourhood or a city is a circle
// with the radius of its bounding box (at least 0.3 km, at most 25).
package geocode

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/lcommit/nearby/internal/fetch"
)

// URL is the search endpoint (tests point it elsewhere).
var URL = "https://nominatim.openstreetmap.org/search"

// UserAgent names nearby, nothing about who runs it.
const UserAgent = "nearby/1.0 (+https://github.com/lcommit/nearby; one lookup per address, cached)"

// Hit is one place Nominatim gave for a query.
type Hit struct {
	Lat      float64 `json:"lat"`
	Lon      float64 `json:"lon"`
	ApproxKm float64 `json:"approx_km,omitempty"` // 0: a point
}

type answer struct {
	Hits []Hit     `json:"hits,omitempty"`
	At   time.Time `json:"at"`
}

// Coder asks Nominatim, one query a second, and caches every answer
// (found or not) in its file for good.
type Coder struct {
	file  string
	mu    sync.Mutex
	cache map[string]answer
	last  time.Time
	Gap   time.Duration
	cl    *http.Client
	asked int
	dirty bool
}

// New is a coder caching in file (geocode.json in nearby's data folder).
func New(file string) *Coder {
	c := &Coder{file: file, cache: map[string]answer{}, Gap: 1100 * time.Millisecond,
		cl: &http.Client{Timeout: 20 * time.Second}}
	if b, err := os.ReadFile(file); err == nil {
		json.Unmarshal(b, &c.cache)
	}
	return c
}

// Asked is how many queries went to Nominatim (not the cache).
func (c *Coder) Asked() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.asked
}

func key(q string) string { return strings.ToLower(strings.Join(strings.Fields(q), " ")) }

// Cached is q's answer when it was ever asked.
func (c *Coder) Cached(q string) ([]Hit, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	a, ok := c.cache[key(q)]
	return a.Hits, ok
}

// Lookup is q's places: from the cache, else asked (err: couldn't ask;
// not cached, asked again next time).
func (c *Coder) Lookup(q string) ([]Hit, error) {
	if h, ok := c.Cached(q); ok {
		return h, nil
	}
	c.mu.Lock()
	if wait := c.Gap - time.Since(c.last); wait > 0 {
		time.Sleep(wait)
	}
	c.last = time.Now()
	c.asked++
	c.mu.Unlock()
	hits, err := c.ask(q)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	c.cache[key(q)] = answer{Hits: hits, At: time.Now().UTC().Truncate(time.Second)}
	c.dirty = true
	c.mu.Unlock()
	return hits, nil
}

func (c *Coder) ask(q string) ([]Hit, error) {
	u := URL + "?" + url.Values{"q": {q}, "format": {"jsonv2"}, "limit": {"5"}}.Encode()
	req, err := http.NewRequest("GET", u, nil)
	if err != nil {
		return nil, err
	}
	host := req.URL.Host
	if until, why, ok := fetch.Resting(host, time.Now()); ok {
		return nil, fmt.Errorf("%s said no (%s); resting until %s", host, why, until.Local().Format("Mon 3:04pm"))
	}
	req.Header.Set("User-Agent", UserAgent)
	req.Header.Set("Accept", "application/json")
	resp, err := c.cl.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == 403 || resp.StatusCode == 429 || resp.StatusCode == 503 {
		fetch.Refused(host, resp.Status, resp.Header.Get("Retry-After"), time.Now())
		return nil, fmt.Errorf("nominatim: %s", resp.Status)
	}
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("nominatim: %s", resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	return parse(b)
}

// parse reads Nominatim's jsonv2 answer.
func parse(b []byte) ([]Hit, error) {
	var rs []struct {
		Lat, Lon    string
		Box         []string `json:"boundingbox"` // minlat, maxlat, minlon, maxlon
		Type        string   `json:"type"`
		Category    string   `json:"category"`
		AddressType string   `json:"addresstype"`
	}
	if err := json.Unmarshal(b, &rs); err != nil {
		return nil, err
	}
	hits := []Hit{}
	for _, r := range rs {
		lat, e1 := strconv.ParseFloat(r.Lat, 64)
		lon, e2 := strconv.ParseFloat(r.Lon, 64)
		if e1 != nil || e2 != nil {
			continue
		}
		h := Hit{Lat: lat, Lon: lon}
		switch r.AddressType {
		case "house", "building", "amenity", "shop", "tourism", "office", "leisure_point":
			// a point
		default:
			h.ApproxKm = boxKm(r.Box, lat)
			if r.Type == "house" || r.Category == "building" {
				h.ApproxKm = 0
			}
		}
		hits = append(hits, h)
	}
	return hits, nil
}

// boxKm is a bounding box's radius (half its diagonal), as a circle's:
// at least 0.3 km, at most 25; under 0.15 km it is a point.
func boxKm(box []string, lat float64) float64 {
	if len(box) != 4 {
		return 1
	}
	var v [4]float64
	for i, s := range box {
		f, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return 1
		}
		v[i] = f
	}
	dy := (v[1] - v[0]) * 110.57
	dx := (v[3] - v[2]) * 111.32 * math.Cos(lat*math.Pi/180)
	r := math.Hypot(dx, dy) / 2
	switch {
	case r < 0.15:
		return 0
	case r < 0.3:
		return 0.3
	case r > 25:
		return 25
	}
	return math.Round(r*10) / 10
}

// Save writes the cache, when anything new was asked.
func (c *Coder) Save() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.dirty {
		return nil
	}
	b, err := json.Marshal(c.cache)
	if err != nil {
		return err
	}
	os.MkdirAll(filepath.Dir(c.file), 0o700)
	tmp := c.file + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	c.dirty = false
	return os.Rename(tmp, c.file)
}
