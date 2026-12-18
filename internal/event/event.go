// Package event is what every source turns its listings into, and how the
// same event found on two sites becomes one.
package event

import (
	"html"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
)

// Event is one thing happening somewhere at some time.
type Event struct {
	ID      string    `json:"id"`     // source:its id
	Source  string    `json:"source"` // luma, meetup, eventbrite, allevents, do512…
	Title   string    `json:"title"`
	Summary string    `json:"summary,omitempty"` // a line or two, from the listing
	Desc    string    `json:"desc,omitempty"`    // the whole description, when the listing has it
	Start   time.Time `json:"start"`
	End     time.Time `json:"end,omitzero"`
	NoTime  bool      `json:"no_time,omitempty"` // the listing gave a day, not a time

	Venue   string  `json:"venue,omitempty"`
	Address string  `json:"address,omitempty"`
	Area    string  `json:"area,omitempty"` // neighbourhood, when there's one
	Lat     float64 `json:"lat,omitempty"`
	Lon     float64 `json:"lon,omitempty"`
	// ApproxKm: the point is only somewhere within this many km (placed
	// from a street, a park or a town by geocoding); 0 exact.
	ApproxKm float64 `json:"approx_km,omitempty"`
	Online   bool    `json:"online,omitempty"`

	URL      string   `json:"url"`
	Host     string   `json:"host,omitempty"`    // the group, calendar or organizer
	HostID   string   `json:"host_id,omitempty"` // source:id of the host, for rules
	Going    int      `json:"going,omitempty"`
	Price    string   `json:"price,omitempty"`  // "free", "$15", "" unknown
	Series   string   `json:"series,omitempty"` // what the source says about repeats ("Every week on Wednesday", "Through Dec 27")
	Category string   `json:"category,omitempty"`
	Tags     []string `json:"tags,omitempty"`
	Also     []string `json:"also,omitempty"` // the same event's other postings (URLs; Postings has them whole)

	FirstSeen time.Time `json:"first_seen"`

	// Postings: when more than one site or group posted this event, every
	// posting of it, the one shown above first (see fold.go). Empty for an
	// event posted once.
	Postings []*Event `json:"postings,omitempty"`

	// worked out at sync time
	Promo  int      `json:"promo"`         // promotional score: hidden from 3 up
	Why    []string `json:"why,omitempty"` // the reasons, both ways
	Repeat int      `json:"repeat,omitempty"`
}

// Ends is when the event is over: its end, or a guess when there's none.
func (e *Event) Ends() time.Time {
	if !e.End.IsZero() && e.End.After(e.Start) {
		return e.End
	}
	if e.NoTime {
		y, m, d := e.Start.Date()
		return time.Date(y, m, d, 23, 59, 0, 0, e.Start.Location())
	}
	return e.Start.Add(2 * time.Hour)
}

// Live says whether it's on right now.
func (e *Event) Live(now time.Time) bool {
	return !e.Start.After(now) && e.Ends().After(now)
}

// Over says whether it's finished.
func (e *Event) Over(now time.Time) bool { return !e.Ends().After(now) }

// LensText is what lenses match in, in two parts: the event's own name
// for itself (title, host, category, tags), where any word counts, and the
// start of its description, where only phrases do ("run club" yes,
// "running" no: "we've been running since 2019" isn't a run).
func (e *Event) LensText() (name, about string) {
	d := e.Desc
	if len(d) > 500 {
		d = d[:500]
	}
	name = strings.ToLower(e.Title + "\n" + e.Host + "\n" + e.Category + "\n" + strings.Join(e.Tags, " "))
	about = strings.ToLower(e.Summary + "\n" + d)
	return name, about
}

// Text is everything a keyword can match in.
func (e *Event) Text() string {
	return strings.ToLower(e.Title + "\n" + e.Summary + "\n" + e.Desc + "\n" + e.Host + "\n" + e.Category + "\n" + strings.Join(e.Tags, " "))
}

var tag = regexp.MustCompile(`<[^>]*>`)

// Clean tidies the one-line fields: HTML entities decoded (some sites
// escape twice: "&amp;amp;"), stray tags dropped ("<span>Free" from Do512),
// and runs of whitespace squeezed so they line up in columns.
func (e *Event) Clean() {
	for _, f := range []*string{&e.Title, &e.Venue, &e.Address, &e.Area, &e.Host, &e.Series, &e.Category} {
		*f = OneLine(*f)
	}
	if strings.Contains(strings.ToLower(e.Venue), "online event") || strings.EqualFold(e.Venue, "online") {
		e.Online = true
	}
}

// OneLine is s as plain text on one line.
func OneLine(s string) string {
	for i := 0; i < 3 && strings.Contains(s, "&"); i++ {
		u := html.UnescapeString(s)
		if u == s {
			break
		}
		s = u
	}
	s = tag.ReplaceAllString(s, " ")
	return strings.Join(strings.Fields(s), " ")
}

// SortByStart puts the soonest first; a day-only listing goes after its
// day's timed ones.
func SortByStart(evs []*Event) {
	key := func(e *Event) time.Time {
		if e.NoTime {
			return e.Ends()
		}
		return e.Start
	}
	sort.SliceStable(evs, func(i, j int) bool { return key(evs[i]).Before(key(evs[j])) })
}

// Norm is a title squeezed for comparing: lower case, letters and digits.
func Norm(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// SeriesKey groups the occurrences of one thing: same host (or venue), same
// title.
func (e *Event) SeriesKey() string {
	who := e.HostID
	if who == "" {
		who = Norm(e.Venue)
	}
	return who + "|" + Norm(e.Title)
}

// sameDayNoTime: one of them gave only a day, and it's the other's day.
func sameDayNoTime(a, b *Event) bool {
	if !a.NoTime && !b.NoTime {
		return false
	}
	ay, am, ad := a.Start.Date()
	by, bm, bd := b.Start.In(a.Start.Location()).Date()
	return ay == by && am == bm && ad == bd
}

func richness(e *Event) int {
	n := len(e.Desc)/200 + len(e.Summary)/100
	if e.Lat != 0 {
		n += 2
	}
	if !e.NoTime {
		n += 3
	}
	if e.Going > 0 {
		n++
	}
	return n
}

func appendNew(xs []string, s string) []string {
	if s == "" {
		return xs
	}
	for _, x := range xs {
		if x == s {
			return xs
		}
	}
	return append(xs, s)
}
