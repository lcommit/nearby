package publish

import (
	"encoding/xml"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lcommit/nearby/internal/event"
)

var now = time.Date(2026, 12, 17, 12, 0, 0, 0, time.FixedZone("PST", -8*3600))

func ev(id, src, venue, addr string, start time.Time) *event.Event {
	return &event.Event{ID: id, Source: src, Title: "T " + id, Venue: venue, Address: addr, Start: start,
		URL: "https://example.com/" + id}
}

func TestRowsDropPastAndPrivate(t *testing.T) {
	soon := now.Add(5 * time.Hour)
	evs := []*event.Event{
		ev("a", "meetup", "Maker Space", "100 Main St, Springfield, IL 62701", soon),
		ev("past", "luma", "X", "", now.Add(-10*time.Hour)),
		ev("p-bar", "partiful", "The Corner Bar", "500 Market St, Springfield, IL 62701", soon),
		ev("p-addr", "partiful", "2940 Elm St", "2940 Elm St, Springfield, IL 62702", soon),
		ev("p-corner", "partiful", "5th St & Oak St", "", soon),
		ev("p-house", "partiful", "Alex's House", "", soon),
		ev("p-none", "partiful", "", "", soon),
	}
	ongoing := ev("on", "dothebay", "Lights", "", now.Add(-48*time.Hour))
	ongoing.End = now.Add(48 * time.Hour)
	evs = append(evs, ongoing)
	// a house party folded with a public posting stays off too
	c := ev("c", "luma", "Somewhere", "", soon)
	c.Postings = []*event.Event{ev("c", "luma", "Somewhere", "", soon), ev("c2", "partiful", "12 Oak Ln", "", soon)}
	evs = append(evs, c)

	got := map[string]bool{}
	for _, r := range Rows(evs, now) {
		got[r.ID] = true
	}
	for _, id := range []string{"a", "p-bar", "on"} {
		if !got[id] {
			t.Errorf("%s should be listed", id)
		}
	}
	for _, id := range []string{"past", "p-addr", "p-corner", "p-house", "p-none", "c"} {
		if got[id] {
			t.Errorf("%s should not be listed", id)
		}
	}
}

func TestCityAndExcerpt(t *testing.T) {
	cases := map[string]string{
		"100 Main St, Springfield, IL 62701, USA":       "Springfield",
		"12 Lake St, Oak Park":                          "Oak Park",
		"1 Riverside Dr, Austin, TX 78704, USA, Austin": "Austin",
		"653 Chenery St.":                               "",
	}
	for addr, want := range cases {
		if got := City(&event.Event{Address: addr}); got != want {
			t.Errorf("City(%q) = %q, want %q", addr, got, want)
		}
	}
	long := strings.Repeat("word ", 100)
	x := Excerpt(long)
	if len([]rune(x)) > ExcerptLen+1 || !strings.HasSuffix(x, "…") {
		t.Errorf("excerpt not cut: %q", x)
	}
	if Excerpt("  short\n\n text ") != "short text" {
		t.Errorf("short excerpt changed: %q", Excerpt("  short\n\n text "))
	}
}

func TestNearbyTown(t *testing.T) {
	a := ev("a", "luma", "", "1 Main St, Evanston, IL 60201", now.Add(time.Hour))
	a.Lat, a.Lon = 42.04, -87.69
	b := ev("b", "dothebay", "", "2 Main St", now.Add(time.Hour))
	b.Lat, b.Lon = 42.041, -87.691
	far := ev("far", "dothebay", "", "", now.Add(time.Hour))
	far.Lat, far.Lon = 41.5, -88.5
	guessed := ev("g", "dothebay", "", "", now.Add(time.Hour))
	guessed.Lat, guessed.Lon, guessed.ApproxKm = 42.04, -87.69, 5
	rs := Rows([]*event.Event{a, b, far, guessed}, now)
	by := map[string]Row{}
	for _, r := range rs {
		by[r.ID] = r
	}
	if by["b"].City != "Evanston" || by["far"].City != "" || by["g"].City != "" || by["g"].Lat != 0 {
		t.Errorf("towns: b=%q far=%q g=%q lat=%v", by["b"].City, by["far"].City, by["g"].City, by["g"].Lat)
	}
}

// The site holds the events and nothing about the person running nearby.
func TestWriteKeepsThePublisherOut(t *testing.T) {
	dir := t.TempDir()
	e := ev("a", "meetup", "Maker Space", "100 Main St, Springfield, IL 62701", now.Add(time.Hour))
	e.Desc = "Bring a laptop; we build things, together, and talk about them\nafterwards."
	rows := Rows([]*event.Event{e}, now)
	o := Options{Title: "Springfield events", Region: "Springfield", SiteURL: "https://events.example.com",
		Contact: "hello@example.com", From: "Example Publisher", TZ: "America/Chicago"}
	if err := Write(dir, rows, now, now, o); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"index.html", "about.html", "events.json", "events.csv", "events.ics", "feed.xml", "README.md", "favicon.svg", "fonts/figtree.woff2"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Errorf("missing %s", f)
		}
	}
	js, _ := os.ReadFile(filepath.Join(dir, "events.json"))
	for _, bad := range []string{`"place"`, `"going"`, `"decision`, `"saved"`, `"lat":0`} {
		if strings.Contains(string(js), bad) {
			t.Errorf("events.json has %s", bad)
		}
	}
	ics, _ := os.ReadFile(filepath.Join(dir, "events.ics"))
	for _, l := range strings.Split(string(ics), "\r\n") {
		if len(l) > 75 {
			t.Errorf("ics line over 75 octets: %q", l)
		}
	}
	if !strings.Contains(strings.ReplaceAll(string(ics), "\r\n ", ""), `Bring a laptop\; we build things\, together\, and talk about them afterwards.\n\nhttps://example.com/a`) {
		t.Errorf("ics description not escaped:\n%s", ics)
	}
	feed, _ := os.ReadFile(filepath.Join(dir, "feed.xml"))
	if err := xml.Unmarshal(feed, new(struct{})); err != nil {
		t.Errorf("feed.xml: %v", err)
	}
	page, _ := os.ReadFile(filepath.Join(dir, "index.html"))
	for _, want := range []string{"Springfield events", "hello@example.com", "America/Chicago", "meetup", RepoURL} {
		if !strings.Contains(string(page), want) {
			t.Errorf("index.html lacks %q", want)
		}
	}
	csv, _ := os.ReadFile(filepath.Join(dir, "events.csv"))
	if lines := strings.Count(string(csv), "\n"); lines != 2 {
		t.Errorf("csv has %d lines, want header + 1", lines)
	}
}

// Nothing in the site comes from anywhere but the rows and the options:
// a sentinel planted in the data folder and the config never shows up.
func TestWriteReadsNoUserFiles(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("NEARBY_DATA", filepath.Join(home, "data"))
	t.Setenv("NEARBY_CONFIG", filepath.Join(home, "config"))
	const secret = "SENTINEL-WHERE-I-LIVE"
	for _, d := range []string{"data", "config"} {
		os.MkdirAll(filepath.Join(home, d), 0o700)
		os.WriteFile(filepath.Join(home, d, "x.json"), []byte(secret), 0o600)
	}
	dir := t.TempDir()
	rows := Rows([]*event.Event{ev("a", "luma", "Hall", "1 Main St, Springfield, IL 62701", now.Add(time.Hour))}, now)
	if err := Write(dir, rows, now, now, Options{Title: "Events", Region: "here", TZ: "UTC"}); err != nil {
		t.Fatal(err)
	}
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			b, _ := os.ReadFile(p)
			if strings.Contains(string(b), secret) {
				t.Errorf("%s has the sentinel", p)
			}
		}
		return nil
	})
}
