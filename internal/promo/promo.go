// Package promo decides what's a promotion rather than a happening: things
// on all the time (a show running for weeks, a tour sold daily), venues
// and promoters filling the listings, and sales talk. Repeating isn't
// enough by itself: a weekly book club or run club is exactly what
// you're looking for, so community signs count the other way. Every
// point comes with its reason, shown in the app.
package promo

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"

	"github.com/lcommit/nearby/internal/event"
)

// Hide is the score from which an event is hidden.
const Hide = 3

// Counts are what's known across all the events in the window.
type Counts struct {
	City       string         // titles stuffed with it read like ads
	SeriesDays map[string]int // series key → days it's on
	HostEvents map[string]int // host id → events listed
}

// NewCounts counts series days and host volume.
func NewCounts(evs []*event.Event) Counts {
	c := Counts{SeriesDays: map[string]int{}, HostEvents: map[string]int{}}
	days := map[string]map[string]bool{}
	for _, e := range evs {
		k := e.SeriesKey()
		if days[k] == nil {
			days[k] = map[string]bool{}
		}
		days[k][e.Start.Format("2006-01-02")] = true
		if e.HostID != "" {
			c.HostEvents[e.HostID]++
		}
	}
	for k, d := range days {
		c.SeriesDays[k] = len(d)
	}
	return c
}

type words struct {
	pts   int
	label string
	re    *regexp.Regexp
}

func w(pts int, label string, list ...string) words {
	var alts []string
	for _, s := range list {
		alts = append(alts, regexp.QuoteMeta(s))
	}
	return words{pts, label, regexp.MustCompile(`(?i)(^|[^a-z])(` + strings.Join(alts, "|") + `)([^a-z]|$)`)}
}

var signals = []words{
	w(2, "sales talk", "happy hour", "drink special", "drink specials", "bottomless", "bogo", "% off", "discount", "promo code", "use code",
		"bottle service", "vip table", "table reservation", "table reservations", "guest list", "free entry before", "ladies drink free",
		"limited time", "early bird", "selling fast", "don't miss out", "dont miss out", "#1", "best party", "biggest party",
		"brunch party", "day party", "tickets on sale", "pre-order", "preorder", "order pickup", "pick up your", "pick-up"),
	w(3, "a sales pitch", "real estate investing", "passive income", "financial freedom", "wealth building", "build wealth", "crypto", "forex",
		"day trading", "trading masterclass", "network marketing", "business opportunity", "make money", "free seminar", "free webinar",
		"credit repair", "dropshipping", "amazon fba", "six figure", "6-figure", "7-figure", "millionaire"),
	w(3, "a nightlife promotion", "male revue", "male strippers", "strip club", "strippers", "party bus", "bachelorette party",
		"bachelorette parties", "hens party"),
	w(2, "a sold-by-the-seat experience", "escape room", "ghost tour", "pub crawl", "bar crawl", "boat tour", "segway", "sightseeing", "haunted tour", "food tour", "cruise"),
	w(2, "a self-improvement pitch", "unlock your", "transform your", "secrets of", "secret to", "master public speaking", "captivate",
		"level up your", "boost your", "manifest", "law of attraction", "high-performance", "high performance", "mindset mastery", "sales training"),
	w(1, "a speed-dating company", "speed dating", "singles mixer", "singles event"),
}

var community = w(-2, "community",
	"club", "group", "meetup", "discussion", "discuss", "volunteer", "volunteers", "community", "potluck", "all levels",
	"all paces", "all are welcome", "everyone welcome", "bring a friend", "newcomers", "free and open", "book club",
	"study group", "reading group", "circle", "salon", "hangout", "hang out", "pickup game", "pick-up game", "pickup soccer", "pickup basketball", "run club")

var daily = regexp.MustCompile(`(?i)every ?day|daily|nightly`)

// Score works out e's promotional score and why.
func Score(e *event.Event, c Counts) (int, []string) {
	score := 0
	var why []string
	add := func(pts int, format string, a ...any) {
		score += pts
		sign := "+"
		if pts < 0 {
			sign = "−"
			pts = -pts
		}
		why = append(why, fmt.Sprintf("%s%d %s", sign, pts, fmt.Sprintf(format, a...)))
	}
	text := e.Title + "\n" + e.Summary + "\n" + firstN(e.Desc, 1500)

	// on all the time
	runDays := 0
	if !e.End.IsZero() {
		runDays = int(e.End.Sub(e.Start).Hours() / 24)
	}
	switch {
	case strings.HasPrefix(e.Series, "Through "):
		add(3, "runs for weeks (%s)", strings.ToLower(e.Series[:1])+e.Series[1:])
	case runDays >= 3:
		add(3, "runs for %d days", runDays)
	case daily.MatchString(e.Series):
		add(2, "on every day (%s)", e.Series)
	}
	days := c.SeriesDays[e.SeriesKey()]
	e.Repeat = days
	switch {
	case days >= 5:
		add(2, "on %d different days this week", days)
	case days >= 3, days >= 2 && e.Source != "meetup" && e.Source != "luma":
		add(1, "on %d days this week", days)
	}
	if n := c.HostEvents[e.HostID]; e.HostID != "" && n >= 10 && e.Source != "meetup" {
		add(2, "its organizer lists %d events", n)
	}
	if (days >= 2 || e.Series != "") && e.HostID == "" && e.Source != "meetup" && e.Source != "luma" {
		add(1, "put on by the venue, again and again")
	}

	// talk
	ad := false // a strong sign it's an ad: then its community words don't count
	for _, s := range signals {
		if m := s.re.FindStringSubmatch(text); m != nil {
			add(s.pts, "%s (%q)", s.label, strings.ToLower(m[2]))
			ad = ad || s.pts >= 3
		}
	}
	if shouting(e.Title) {
		add(1, "a shouting title")
	}
	if c.City != "" && seoTitle(e.Title, c.City) {
		add(1, "a title written for search engines")
	}
	if weeklyRe.MatchString(e.Title) {
		add(1, "sold as a weekly show")
	}

	for _, t := range e.Tags {
		if t == "sponsored" {
			add(2, "a paid listing (sponsored)")
			break
		}
	}

	// community
	if e.Source == "meetup" {
		add(-1, "a Meetup group")
	}
	for _, t := range e.Tags {
		if strings.HasPrefix(t, "rated ") {
			add(-1, "the group is %s", t)
			break
		}
	}
	if m := community.re.FindStringSubmatch(e.Title + "\n" + e.Summary + "\n" + e.Host); m != nil && !ad {
		add(-2, "sounds like a community (%q)", strings.ToLower(m[2]))
	}
	if e.Price == "free" {
		add(-1, "free")
	}
	return score, why
}

var weeklyRe = regexp.MustCompile(`(?i)\b(weekly|nightly|every (night|friday|saturday))\b`)

// seoTitle: the city and its state in the title ("Austin, TX", "Austin TX"),
// or the city among three or more | or - separated parts.
func seoTitle(t, city string) bool {
	lt := strings.ToLower(t)
	c := strings.ToLower(city)
	if !strings.Contains(lt, c) {
		return false
	}
	if regexp.MustCompile(`(?i)` + regexp.QuoteMeta(c) + `,? ?(tx|texas|ny|ca|il|co|wa|tn|ma)\b`).MatchString(t) {
		return true
	}
	return strings.Count(t, "|")+strings.Count(t, " - ") >= 2
}

func firstN(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// shouting: mostly capitals over several words, or a pile of ! and emoji.
func shouting(t string) bool {
	up, low, sym := 0, 0, 0
	for _, r := range t {
		switch {
		case unicode.IsUpper(r):
			up++
		case unicode.IsLower(r):
			low++
		case r == '!' || r > 0x2600:
			sym++
		}
	}
	return (up > 8 && up > 3*low) || sym >= 4
}
