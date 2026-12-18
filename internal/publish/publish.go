// Package publish turns a sync's snapshot into a public list: a static
// site (index.html), the data as JSON and CSV, a calendar file (.ics), an
// Atom feed of newly found events and a README.
//
// What goes out is the DATASET only: what the sites listed. Nothing of the
// person running nearby goes with it: not the config, not the snapshot's
// place (where the sync was centred), nothing from the data folder but
// the events. Each event keeps its basics, a short excerpt of its
// description and a link back to every page that listed it.
//
// Private gatherings stay off: a Partiful event is kept only when it is at
// a named venue, never when its venue is a bare street address (a home).
package publish

import (
	"math"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/lcommit/nearby/internal/event"
)

// RepoURL is where nearby lives.
const RepoURL = "https://github.com/lcommit/nearby"

// Options say what the site calls itself and where it lives.
type Options struct {
	Title   string // "Springfield events"
	SiteURL string // https://events.example.com (no trailing slash)
	Contact string // an email address for the page and README; "" leaves it out
	RepoURL string // where the tool is; "" is RepoURL
	Region  string // "Springfield", for the copy
	From    string // who publishes it
	FromURL string // a link for From; "" leaves it unlinked
	TZ      string // the region's time zone, for the page's days and times
}

// Row is one public event.
type Row struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	Start     time.Time `json:"start"`
	End       time.Time `json:"end,omitzero"`
	DateOnly  bool      `json:"date_only,omitempty"` // the listing gave a day, not a time
	City      string    `json:"city,omitempty"`
	Venue     string    `json:"venue,omitempty"`
	Address   string    `json:"address,omitempty"`
	Lat       float64   `json:"lat,omitempty"`
	Lon       float64   `json:"lon,omitempty"`
	Online    bool      `json:"online,omitempty"`
	Host      string    `json:"host,omitempty"`
	Price     string    `json:"price,omitempty"`
	Category  string    `json:"category,omitempty"`
	Tags      []string  `json:"tags,omitempty"`
	Series    string    `json:"series,omitempty"`
	RSVPs     int       `json:"rsvps,omitempty"`
	Excerpt   string    `json:"excerpt,omitempty"`
	Source    string    `json:"source"`
	URL       string    `json:"url"`
	AlsoURLs  []string  `json:"also_urls,omitempty"`
	Promo     int       `json:"promo_score"`
	PromoWhy  []string  `json:"promo_reasons,omitempty"`
	FirstSeen time.Time `json:"first_seen"`

	area string // the listing's area, for a town when there's none
}

// ExcerptLen is about how long an excerpt is, in characters.
const ExcerptLen = 240

// Rows are the snapshot's events that belong on the public list, soonest
// first: not over yet at now, and not private.
func Rows(evs []*event.Event, now time.Time) []Row {
	var out []Row
	for _, e := range evs {
		end := e.End
		if end.IsZero() {
			end = e.Start.Add(3 * time.Hour)
		}
		if end.Before(now) || Private(e) {
			continue
		}
		out = append(out, row(e))
	}
	fillCities(out)
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].Start.Equal(out[j].Start) {
			return out[i].Start.Before(out[j].Start)
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// Private: an event that may be at someone's home. Partiful lists house
// parties; one is kept only at a named venue.
func Private(e *event.Event) bool {
	for _, p := range e.AllPostings() {
		if p.Source == "partiful" && !namedVenue(p.Venue) {
			return true
		}
	}
	return false
}

// streetish: a street address, a corner, or words for a home or a secret.
var streetish = regexp.MustCompile(`(?i)^\d|\b(st|street|ave|avenue|rd|road|blvd|dr|drive|way|ln|lane|ct|court|pl|place|ter|terrace|cir|circle)\.?$|\b(house|home|apartment|apt|residence|backyard|address|tba|tbd|private|secret|dm)\b`)

// namedVenue: the venue is a name ("Madrone Art Bar"), not an address
// ("2940 16th St", "29th St & Diamond St"), a home ("Sam's house")
// or nothing.
func namedVenue(venue string) bool {
	v := strings.TrimSpace(venue)
	if v == "" || streetish.MatchString(v) {
		return false
	}
	return true
}

func row(e *event.Event) Row {
	r := Row{
		ID: e.ID, Title: clean(e.Title), Start: e.Start, End: e.End, DateOnly: e.NoTime,
		Venue: clean(e.Venue), Address: clean(e.Address), Lat: e.Lat, Lon: e.Lon, Online: e.Online,
		Host: clean(e.Host), Price: e.Price, Category: e.Category, Series: e.Series,
		RSVPs: e.Going, Source: e.Source, URL: e.URL,
		Promo: e.Promo, PromoWhy: e.Why, FirstSeen: e.FirstSeen,
	}
	if e.ApproxKm > 0 { // a guessed point is not a place
		r.Lat, r.Lon = 0, 0
	}
	r.City, r.area = City(e), clean(e.Area)
	for _, t := range e.Tags {
		if t = strings.TrimSpace(t); t != "" {
			r.Tags = append(r.Tags, t)
		}
	}
	seen := map[string]bool{e.URL: true}
	for _, p := range e.AllPostings() {
		if !seen[p.URL] && p.URL != "" {
			seen[p.URL] = true
			r.AlsoURLs = append(r.AlsoURLs, p.URL)
		}
		if r.Excerpt == "" {
			r.Excerpt = Excerpt(firstOf(p.Summary, p.Desc))
		}
	}
	for _, u := range e.Also {
		if !seen[u] && u != "" {
			seen[u] = true
			r.AlsoURLs = append(r.AlsoURLs, u)
		}
	}
	if r.Excerpt == "" {
		r.Excerpt = Excerpt(firstOf(e.Summary, e.Desc))
	}
	return r
}

func firstOf(s ...string) string {
	for _, x := range s {
		if strings.TrimSpace(x) != "" {
			return x
		}
	}
	return ""
}

var spaces = regexp.MustCompile(`\s+`)

func clean(s string) string { return strings.TrimSpace(spaces.ReplaceAllString(s, " ")) }

// Excerpt is the start of a description: one line, cut at a word near
// ExcerptLen characters, with "…" when cut.
func Excerpt(s string) string {
	s = clean(s)
	rs := []rune(s)
	if len(rs) <= ExcerptLen {
		return s
	}
	cut := ExcerptLen
	for i := ExcerptLen; i > ExcerptLen*2/3; i-- {
		if unicode.IsSpace(rs[i]) {
			cut = i
			break
		}
	}
	return strings.TrimRightFunc(string(rs[:cut]), func(r rune) bool { return unicode.IsSpace(r) || unicode.IsPunct(r) }) + "…"
}

// city from an address: "…, Springfield, IL 62701, USA" → Springfield;
// "100 Main St, Springfield" → Springfield.
var (
	cityState = regexp.MustCompile(`,\s*([A-Za-z][A-Za-z .'-]+?),\s*([A-Z]{2})\b`)
	cityTail  = regexp.MustCompile(`,\s*([A-Za-z][A-Za-z .'-]+?)\s*$`)
)

// City is the town an event is in, when its listing says.
func City(e *event.Event) string {
	for _, p := range append([]*event.Event{e}, e.AllPostings()...) {
		if m := cityState.FindStringSubmatch(p.Address); m != nil {
			return title(m[1])
		}
	}
	for _, p := range append([]*event.Event{e}, e.AllPostings()...) {
		a := strings.TrimSuffix(strings.TrimSpace(p.Address), ", USA")
		if m := cityTail.FindStringSubmatch(a); m != nil && !strings.ContainsAny(m[1], "0123456789") && len(m[1]) > 2 {
			return title(m[1])
		}
	}
	return ""
}

// NearKm is how near an event with a known town must be to lend its town
// to one whose listing named none.
const NearKm = 1.5

// fillCities gives an event with a point but no town the town of the
// nearest event that has one, within NearKm: the listings say, nearby guesses
// nothing else.
func fillCities(rs []Row) {
	type pt struct {
		lat, lon float64
		city     string
	}
	var known []pt
	for _, r := range rs {
		if r.City != "" && (r.Lat != 0 || r.Lon != 0) {
			known = append(known, pt{r.Lat, r.Lon, r.City})
		}
	}
	for i := range rs {
		r := &rs[i]
		if r.City != "" || (r.Lat == 0 && r.Lon == 0) {
			continue
		}
		best, bd := "", NearKm
		for _, k := range known {
			if d := km(r.Lat, r.Lon, k.lat, k.lon); d < bd {
				best, bd = k.city, d
			}
		}
		r.City = best
	}
	for i := range rs { // last, the area the listing names ("Downtown")
		if rs[i].City == "" {
			rs[i].City = rs[i].area
		}
	}
}

func km(lat1, lon1, lat2, lon2 float64) float64 {
	const R = 6371.0
	p1, p2 := lat1*math.Pi/180, lat2*math.Pi/180
	dp, dl := p2-p1, (lon2-lon1)*math.Pi/180
	a := math.Sin(dp/2)*math.Sin(dp/2) + math.Cos(p1)*math.Cos(p2)*math.Sin(dl/2)*math.Sin(dl/2)
	return 2 * R * math.Asin(math.Sqrt(a))
}

func title(s string) string {
	s = clean(s)
	if strings.ToUpper(s) == s || strings.ToLower(s) == s {
		ws := strings.Fields(strings.ToLower(s))
		for i, w := range ws {
			ws[i] = strings.ToUpper(w[:1]) + w[1:]
		}
		return strings.Join(ws, " ")
	}
	return s
}
