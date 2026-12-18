// Package ui is nearby's terminal app: the upcoming events, grouped by
// day, with search, a few filters and each event's details.
package ui

import (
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
	Weekend
	Week
)

var whenNames = []string{"All", "Today", "Weekend", "7 days"}

func (w When) String() string { return whenNames[w] }

// Filter is what the list shows.
type Filter struct {
	When      When
	Lens      string   // a config lens's name; "" every topic
	Words     []string // search words, all must match
	Free      bool     // only free events
	ShowPromo bool     // include promotional ones (hidden by default)
}

// window is [from, to) for a time filter at now, in loc; to zero means no end.
func window(w When, now time.Time, loc *time.Location) (time.Time, time.Time) {
	n := now.In(loc)
	y, m, d := n.Date()
	midnight := func(days int) time.Time { return time.Date(y, m, d+days, 0, 0, 0, 0, loc) }
	switch w {
	case Today:
		return now, midnight(1)
	case Week:
		return now, midnight(8)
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
	from, to := window(f.When, now, loc)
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
