// Package ui is nearby's terminal app: the upcoming events, grouped by
// day, with search, a few filters and each event's details.
package ui

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/lcommit/nearby/internal/config"
	"github.com/lcommit/nearby/internal/event"
	"github.com/lcommit/nearby/internal/promo"
)

// When is the time filter.
type When int

const (
	All When = iota
	Today
	Tomorrow
	Weekend
	Week
	Month
	Range // the dates in Filter.From and Filter.To
)

var whenNames = []string{"Any time", "Today", "Tomorrow", "This weekend", "Next 7 days", "Next 30 days", "Dates"}

func (w When) String() string { return whenNames[w] }

// Label is how the filter's time shows in the header: "Next 7 days",
// "Dec 20", "Dec 20–27".
func (f Filter) Label() string {
	if f.When != Range {
		return f.When.String()
	}
	last := f.To.AddDate(0, 0, -1)
	switch {
	case !last.After(f.From):
		return f.From.Format("Jan 2")
	case last.Month() == f.From.Month() && last.Year() == f.From.Year():
		return f.From.Format("Jan 2") + "–" + last.Format("2")
	}
	return f.From.Format("Jan 2") + "–" + last.Format("Jan 2")
}

// Filter is what the list shows.
type Filter struct {
	When      When
	Lens      string   // a config lens's name; "" every topic
	Words     []string // search words, all must match
	Free      bool     // only free events
	ShowPromo bool     // include promotional ones (hidden by default)
	// From, To: the days of a Range, local midnights, To the day after the
	// last one.
	From, To time.Time
}

// window is [from, to) for a time filter at now, in loc; to zero means no end.
func window(f Filter, now time.Time, loc *time.Location) (time.Time, time.Time) {
	w := f.When
	n := now.In(loc)
	y, m, d := n.Date()
	midnight := func(days int) time.Time { return time.Date(y, m, d+days, 0, 0, 0, 0, loc) }
	switch w {
	case Today:
		return now, midnight(1)
	case Tomorrow:
		return midnight(1), midnight(2)
	case Week:
		return now, midnight(8)
	case Month:
		return now, midnight(31)
	case Range:
		from := f.From
		if from.Before(now) {
			from = now
		}
		return from, f.To
	case Weekend:
		wd := int(n.Weekday()) // Sunday 0
		switch wd {
		case 0: // Sunday: the rest of today
			return now, midnight(1)
		case 6: // Saturday: today and tomorrow
			return now, midnight(2)
		}
		fri := time.Date(y, m, d+5-wd, 17, 0, 0, 0, loc) // Friday 5pm
		from := fri
		if now.After(from) {
			from = now
		}
		return from, midnight(8 - wd) // through Sunday
	}
	return now, time.Time{}
}

// Apply is the events f lets through at now, soonest first.
func Apply(evs []*event.Event, f Filter, cfg config.Config, now time.Time, loc *time.Location) []*event.Event {
	from, to := window(f, now, loc)
	var out []*event.Event
	for _, e := range evs {
		if e.Over(now) || e.Ends().Before(from) || !to.IsZero() && !e.Start.Before(to) {
			continue
		}
		if !f.ShowPromo && e.Promo >= promo.Hide {
			continue
		}
		if f.Free && e.Price != "free" {
			continue
		}
		if f.Lens != "" && !hasLens(cfg, e, f.Lens) {
			continue
		}
		if len(f.Words) > 0 {
			text := e.Text() + "\n" + strings.ToLower(e.Venue+" "+e.Address+" "+e.Area)
			ok := true
			for _, w := range f.Words {
				if !strings.Contains(text, strings.ToLower(w)) {
					ok = false
					break
				}
			}
			if !ok {
				continue
			}
		}
		out = append(out, e)
	}
	event.SortByStart(out)
	return out
}

func hasLens(cfg config.Config, e *event.Event, lens string) bool {
	for _, l := range cfg.Matches(e.LensText()) {
		if l == lens {
			return true
		}
	}
	return false
}

// DayTitle is a day's heading: "Today", "Tomorrow", else "Sat Dec 13".
func DayTitle(t, now time.Time, loc *time.Location) string {
	ty, tm, td := t.In(loc).Date()
	ny, nm, nd := now.In(loc).Date()
	day := time.Date(ty, tm, td, 0, 0, 0, 0, loc)
	today := time.Date(ny, nm, nd, 0, 0, 0, 0, loc)
	switch {
	case !day.After(today):
		return "Today · " + day.Format("Mon Jan 2")
	case day.Equal(today.AddDate(0, 0, 1)):
		return "Tomorrow · " + day.Format("Mon Jan 2")
	}
	return day.Format("Monday Jan 2")
}

// dayKey is the local date of e's day in the list (a live event that
// began yesterday is today's).
func dayKey(e *event.Event, now time.Time, loc *time.Location) time.Time {
	t := e.Start
	if t.Before(now) {
		t = now
	}
	return t.In(loc)
}

// Clock is a time as people say it: "7pm", "7:30pm".
func Clock(t time.Time) string {
	if t.Minute() == 0 {
		return t.Format("3pm")
	}
	return t.Format("3:04pm")
}

// When is e's time for the list: "7pm", "all day", "now".
func WhenText(e *event.Event, now time.Time, loc *time.Location) string {
	switch {
	case e.NoTime:
		return "all day"
	case e.Live(now):
		return "now"
	}
	return Clock(e.Start.In(loc))
}

// Line is one event as text, for `nearby ls`.
func Line(e *event.Event, now time.Time, loc *time.Location) string {
	parts := []string{WhenText(e, now, loc), e.Title}
	if e.Venue != "" {
		parts = append(parts, "@ "+e.Venue)
	}
	if e.Price != "" {
		parts = append(parts, "("+e.Price+")")
	}
	return strings.Join(parts, "  ") + "\n      " + e.URL
}

var months = map[string]time.Month{}

func init() {
	for m := time.January; m <= time.December; m++ {
		n := strings.ToLower(m.String())
		months[n], months[n[:3]] = m, m
	}
	months["sept"] = time.September
}

var (
	isoDate   = regexp.MustCompile(`^(\d{4})-(\d{1,2})-(\d{1,2})$`)
	slashDate = regexp.MustCompile(`^(\d{1,2})/(\d{1,2})(?:/(\d{2,4}))?$`)
	nameDate  = regexp.MustCompile(`^([a-z]+)\.?\s*(\d{1,2})(?:st|nd|rd|th)?(?:,?\s*(\d{4}))?$`)
	dayOnly   = regexp.MustCompile(`^(\d{1,2})(?:st|nd|rd|th)?$`)
)

// ParseDates reads a day or a span of days as people type them: "dec 20",
// "12/20", "2026-12-20", "dec 20 - 27", "dec 20 to jan 3". A date with no
// year is the next one to come (Jan 3 typed in December is next year's).
// from is the first day's midnight, to the midnight after the last day.
func ParseDates(s string, now time.Time, loc *time.Location) (from, to time.Time, err error) {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" {
		return from, to, fmt.Errorf("type a date, like dec 20, or two, like dec 20 - dec 27")
	}
	parts := splitSpan(s)
	today := midnightOf(now, loc)
	first, err := oneDate(strings.TrimSpace(parts[0]), today, time.Time{}, loc)
	if err != nil {
		return from, to, err
	}
	last := first
	if len(parts) == 2 && strings.TrimSpace(parts[1]) != "" {
		if last, err = oneDate(strings.TrimSpace(parts[1]), today, first, loc); err != nil {
			return from, to, err
		}
	}
	if last.Before(first) {
		return from, to, fmt.Errorf("%s comes before %s", last.Format("Jan 2"), first.Format("Jan 2"))
	}
	return first, last.AddDate(0, 0, 1), nil
}

// splitSpan cuts "a - b", "a to b", "a–b" in two; a lone dash splits only
// when it isn't inside an ISO date ("2026-12-20").
func splitSpan(s string) []string {
	for _, sep := range []string{" to ", " through ", " thru ", " until ", "–", "—", " - "} {
		if p := strings.SplitN(s, sep, 2); len(p) == 2 {
			return p
		}
	}
	if !isoDate.MatchString(s) && strings.Contains(s, "-") {
		return strings.SplitN(s, "-", 2)
	}
	return []string{s}
}

func midnightOf(t time.Time, loc *time.Location) time.Time {
	y, m, d := t.In(loc).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, loc)
}

// oneDate reads one date; after, when set, is the span's first day (a bare
// "27" is in its month, and a date without a year comes on or after it).
func oneDate(s string, today, after time.Time, loc *time.Location) (time.Time, error) {
	bad := fmt.Errorf("%q isn't a date nearby knows: try dec 20, 12/20 or 2026-12-20", s)
	year, month, day := 0, time.Month(0), 0
	switch {
	case isoDate.MatchString(s):
		m := isoDate.FindStringSubmatch(s)
		year, _ = strconv.Atoi(m[1])
		mo, _ := strconv.Atoi(m[2])
		month = time.Month(mo)
		day, _ = strconv.Atoi(m[3])
	case slashDate.MatchString(s):
		m := slashDate.FindStringSubmatch(s)
		mo, _ := strconv.Atoi(m[1])
		month = time.Month(mo)
		day, _ = strconv.Atoi(m[2])
		if m[3] != "" {
			year, _ = strconv.Atoi(m[3])
			if year < 100 {
				year += 2000
			}
		}
	case nameDate.MatchString(s):
		m := nameDate.FindStringSubmatch(s)
		mo, ok := months[m[1]]
		if !ok {
			return time.Time{}, bad
		}
		month = mo
		day, _ = strconv.Atoi(m[2])
		if m[3] != "" {
			year, _ = strconv.Atoi(m[3])
		}
	case dayOnly.MatchString(s) && !after.IsZero():
		m := dayOnly.FindStringSubmatch(s)
		day, _ = strconv.Atoi(m[1])
		month, year = after.Month(), after.Year()
	default:
		return time.Time{}, bad
	}
	if month < 1 || month > 12 || day < 1 || day > 31 {
		return time.Time{}, bad
	}
	if year == 0 {
		switch {
		case !after.IsZero(): // a span's end: in a later month, it may be next year's
			year = after.Year()
			if month < after.Month() {
				year++
			}
		default: // the next one to come
			year = today.Year()
			if time.Date(year, month, day, 0, 0, 0, 0, loc).Before(today) {
				year++
			}
		}
	}
	t := time.Date(year, month, day, 0, 0, 0, 0, loc)
	if t.Day() != day { // Feb 30
		return time.Time{}, bad
	}
	return t, nil
}
