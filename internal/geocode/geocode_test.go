package geocode

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lcommit/nearby/internal/event"
	"github.com/lcommit/nearby/internal/place"
)

var sf = place.Place{City: "San Francisco", Lat: 37.7749, Lon: -122.4194}

// fake is a Nominatim that knows a few queries; no network.
func fake(t *testing.T, asked *[]string) {
	t.Helper()
	answers := map[string]string{
		// a house: a point
		"22 peace plaza #501, san francisco": `[{"lat":"37.7851","lon":"-122.4294","boundingbox":["37.7850","37.7852","-122.4295","-122.4293"],"addresstype":"building","type":"yes","category":"building"}]`,
		// a street: a circle from its box
		"telegraph ave, berkeley": `[{"lat":"37.8600","lon":"-122.2590","boundingbox":["37.84","37.88","-122.262","-122.256"],"addresstype":"road","type":"secondary","category":"highway"}]`,
		// a town far away first, then the one near
		"union square park": `[{"lat":"40.7359","lon":"-73.9911","boundingbox":["40.734","40.737","-73.992","-73.989"],"addresstype":"park","type":"park","category":"leisure"},
			{"lat":"37.7880","lon":"-122.4075","boundingbox":["37.7875","37.7885","-122.408","-122.407"],"addresstype":"park","type":"park","category":"leisure"}]`,
		"daly city": `[{"lat":"37.6879","lon":"-122.4702","boundingbox":["37.65","37.71","-122.50","-122.42"],"addresstype":"town","type":"administrative","category":"boundary"}]`,
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := strings.ToLower(r.URL.Query().Get("q"))
		*asked = append(*asked, q)
		if ua := r.Header.Get("User-Agent"); !strings.HasPrefix(ua, "nearby/") || !strings.Contains(ua, "github.com/lcommit/nearby") {
			t.Errorf("User-Agent %q", ua)
		}
		if a, ok := answers[q]; ok {
			w.Write([]byte(a))
			return
		}
		w.Write([]byte(`[]`))
	}))
	t.Cleanup(srv.Close)
	old := URL
	URL = srv.URL
	t.Cleanup(func() { URL = old })
}

func coder(t *testing.T) *Coder {
	t.Setenv("NEARBY_NET_DIR", t.TempDir())
	c := New(filepath.Join(t.TempDir(), "geocode.json"))
	c.Gap = 0
	return c
}

func TestQueriesOnlyTheEventsOwnText(t *testing.T) {
	e := &event.Event{Venue: "Corner Cafe", Address: "100 Main St, Springfield"}
	qs, least := Queries(e)
	want := []string{"100 Main St, Springfield", "Corner Cafe, Springfield", "Springfield"}
	if strings.Join(qs, "|") != strings.Join(want, "|") || least[2] != 2 || least[0] != 0 {
		t.Fatalf("queries %q %v", qs, least)
	}
	e = &event.Event{Venue: "Riverside Park", Address: "https://www.google.com/maps/place/x, Springfield"}
	if qs, _ := Queries(e); len(qs) != 1 || qs[0] != "Riverside Park" {
		t.Fatalf("a link isn't an address: %q", qs)
	}
	if qs, _ := Queries(&event.Event{}); len(qs) != 0 {
		t.Fatalf("nothing to ask: %q", qs)
	}
}

func TestLocatePointsCirclesAndRange(t *testing.T) {
	var asked []string
	fake(t, &asked)
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	house := &event.Event{ID: "a", Start: now, Venue: "SF Go Club", Address: "22 Peace Plaza #501, San Francisco"}
	street := &event.Event{ID: "b", Start: now.Add(time.Hour), Address: "Telegraph Ave, Berkeley"}
	park := &event.Event{ID: "c", Start: now.Add(2 * time.Hour), Venue: "Union Square Park"}
	town := &event.Event{ID: "d", Start: now.Add(3 * time.Hour), Address: "100 Nowhere Dr, Daly City"}
	online := &event.Event{ID: "e", Start: now, Venue: "Union Square Park", Online: true}
	had := &event.Event{ID: "f", Start: now, Lat: 37.1, Lon: -122.1, Address: "1 Market St, San Francisco"}
	none := &event.Event{ID: "g", Start: now}
	evs := []*event.Event{town, park, street, house, online, had, none}
	c := coder(t)
	if n := c.Locate(evs, []place.Place{sf}, 80, 100, true); n != 4 {
		t.Fatalf("placed %d, want 4", n)
	}
	if house.Lat != 37.7851 || house.ApproxKm != 0 {
		t.Errorf("house %v %v %v", house.Lat, house.Lon, house.ApproxKm)
	}
	if street.ApproxKm < 2 || street.ApproxKm > 3 {
		t.Errorf("a street is a circle from its box: %v", street.ApproxKm)
	}
	if park.Lat != 37.788 || park.ApproxKm != 0 {
		t.Errorf("the park in range, not New York's: %v %v", park.Lat, park.ApproxKm)
	}
	if town.Lat != 37.6879 || town.ApproxKm < 2 {
		t.Errorf("only the town known: a circle of at least 2 km: %v %v", town.Lat, town.ApproxKm)
	}
	if online.Lat != 0 || had.Lat != 37.1 || none.Lat != 0 {
		t.Errorf("online, already placed and textless events left alone")
	}
	for _, q := range asked {
		if strings.Contains(q, "37.") || strings.Contains(q, "francisco") && !strings.Contains(q, "peace") {
			t.Errorf("only the events' own text is sent: %q", q)
		}
	}
	// the answers are kept: nothing is asked again
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	n := len(asked)
	c2 := New(c.file)
	for _, e := range evs {
		if e != had {
			e.Lat, e.Lon, e.ApproxKm = 0, 0, 0
		}
	}
	if got := c2.Locate(evs, []place.Place{sf}, 80, 100, false); got != 4 || len(asked) != n {
		t.Fatalf("from the cache: placed %d, asked %d more", got, len(asked)-n)
	}
}

func TestLocateBudgetAndOff(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Write([]byte(`[]`))
	}))
	defer srv.Close()
	old := URL
	URL = srv.URL
	defer func() { URL = old }()
	evs := []*event.Event{{ID: "a", Address: "1 A St, X"}, {ID: "b", Address: "2 B St, Y"}}
	c := coder(t)
	c.Locate(evs, []place.Place{sf}, 80, 1, true)
	if hits.Load() != 1 {
		t.Fatalf("budget 1: asked %d", hits.Load())
	}
	t.Setenv("NEARBY_GEOCODE", "off")
	c.Locate(evs, []place.Place{sf}, 80, 10, true)
	if hits.Load() != 1 {
		t.Fatalf("NEARBY_GEOCODE=off: asked %d", hits.Load())
	}
}

func TestBoxKm(t *testing.T) {
	if r := boxKm([]string{"37.0", "37.0005", "-122.0", "-121.9995"}, 37); r != 0 {
		t.Errorf("a tiny box is a point: %v", r)
	}
	if r := boxKm([]string{"36", "39", "-123", "-120"}, 37); r != 25 {
		t.Errorf("capped at 25: %v", r)
	}
}

// A refusal from the geocoder is remembered: nothing more is asked until
// its rest ends.
func TestRefusalRemembered(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(429)
	}))
	defer srv.Close()
	old := URL
	URL = srv.URL
	defer func() { URL = old }()
	c := coder(t)
	for range 3 {
		if _, err := c.Lookup("1 A St, X"); err == nil {
			t.Fatal("want an error")
		}
	}
	if hits.Load() != 1 {
		t.Fatalf("asked %d times after a 429", hits.Load())
	}
}
