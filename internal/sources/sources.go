// Package sources reads events from the sites nearby knows: Luma, Meetup,
// Eventbrite, AllEvents, your city's own listings site (the DoStuff
// network: Do512, DoNYC, Do312…), Funcheap (the Bay Area) and Partiful
// (SF, LA, NYC).
package sources

import (
	"encoding/json"
	"html"
	"regexp"
	"strings"
	"time"

	"github.com/lcommit/nearby/internal/event"
	"github.com/lcommit/nearby/internal/fetch"
	"github.com/lcommit/nearby/internal/place"
)

// Ctx is what a source needs to know.
type Ctx struct {
	C     *fetch.Client
	Place place.Place
	Terms []string // search words from the lenses
	Days  int
	Now   time.Time
	Local []string // extra DoStuff hosts from the config
	// DoneHosts are city sites already read this sync (for another area),
	// so a site covering several areas is read once.
	DoneHosts map[string]bool
	// Primary is the first area (where you are): touchy sites run their
	// word searches only there.
	Primary bool
	// Wide is a sync that reads the whole window. Between wide syncs a
	// source with a Wide interval reads only today and tomorrow (Near),
	// and the sync keeps what the last wide one found further ahead.
	Wide bool
	// PerQuery is how many events one search may page through at most
	// (zero: DefaultPerQuery).
	PerQuery int
	Log      func(format string, a ...any)
}

// DefaultPerQuery is how far one search pages when the config doesn't say.
const DefaultPerQuery = 500

// Cap is PerQuery, or its default.
func (c Ctx) Cap() int {
	if c.PerQuery > 0 {
		return c.PerQuery
	}
	return DefaultPerQuery
}

// NearUntil is the end of the near window, today and tomorrow, which every
// sync reads in full: midnight at the end of tomorrow.
func (c Ctx) NearUntil() time.Time {
	y, m, d := c.Now.In(c.Place.Location()).Date()
	t := time.Date(y, m, d+2, 0, 0, 0, 0, c.Place.Location())
	if u := c.Until(); u.Before(t) {
		return u
	}
	return t
}

// End is where this sync's reading stops: the whole window when Wide,
// else the near one.
func (c Ctx) End() time.Time {
	if c.Wide {
		return c.Until()
	}
	return c.NearUntil()
}

// Until is the end of the window: Days days from today, at midnight.
func (c Ctx) Until() time.Time {
	y, m, d := c.Now.In(c.Place.Location()).Date()
	return time.Date(y, m, d+c.Days+1, 0, 0, 0, 0, c.Place.Location())
}

// Source is one site. Every is how often it may be asked at most (zero:
// every sync); in between, the sync keeps what it found last time. Wide is
// how often it reads the whole window (zero: every time it's asked); the
// syncs in between read only today and tomorrow, fully paged, and keep
// what the last wide one found after that.
// Covers, when set, says whether the source has listings for a place at
// all: a sync skips it elsewhere without asking.
type Source struct {
	Name   string
	Fetch  func(Ctx) ([]*event.Event, error)
	Every  time.Duration
	Wide   time.Duration
	Covers func(place.Place) bool
}

// All are the sources by the name the config uses.
var All = []Source{
	{Name: "luma", Fetch: Luma, Wide: 3 * time.Hour},
	{Name: "meetup", Fetch: Meetup, Wide: 3 * time.Hour},
	{Name: "eventbrite", Fetch: Eventbrite, Every: 24 * time.Hour}, // blocks bursts: one small read a day
	{Name: "allevents", Fetch: AllEvents, Wide: 6 * time.Hour},
	{Name: "local", Fetch: Local, Wide: 6 * time.Hour},
	{Name: "funcheap", Fetch: Funcheap, Wide: 6 * time.Hour, Covers: funcheapCovers},
	{Name: "partiful", Fetch: Partiful, Covers: func(p place.Place) bool { return partifulSlug(p) != "" }}, // one page
}

// nextData is a Next.js page's __NEXT_DATA__.
var nextDataRe = regexp.MustCompile(`(?s)<script id="__NEXT_DATA__"[^>]*>(.*?)</script>`)

func nextData(page string, v any) bool {
	m := nextDataRe.FindStringSubmatch(page)
	return m != nil && json.Unmarshal([]byte(m[1]), v) == nil
}

var tagRe = regexp.MustCompile(`(?s)<[^>]*>`)
var spaceRe = regexp.MustCompile(`[ \t]+`)

// plain is HTML squeezed to text, paragraphs kept.
func plain(s string) string {
	s = regexp.MustCompile(`(?i)<br\s*/?>|</p>|</li>|</h\d>`).ReplaceAllString(s, "\n")
	s = tagRe.ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	var lines []string
	blank := false
	for _, l := range strings.Split(s, "\n") {
		l = strings.TrimSpace(spaceRe.ReplaceAllString(l, " "))
		if l == "" {
			if !blank && len(lines) > 0 {
				lines = append(lines, "")
			}
			blank = true
			continue
		}
		blank = false
		lines = append(lines, l)
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

func dashed(s string) string {
	return strings.ReplaceAll(strings.ToLower(strings.TrimSpace(s)), " ", "-")
}

func within(e *event.Event, c Ctx) bool {
	if e.Title == "" || e.Start.IsZero() {
		return false
	}
	if !e.Start.Before(c.End()) || e.Over(c.Now) {
		return false
	}
	return true
}
