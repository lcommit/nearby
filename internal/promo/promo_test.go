package promo

import (
	"testing"
	"time"

	"github.com/lcommit/nearby/internal/event"
)

func at(day, hour int) time.Time { return time.Date(2026, 11, day, hour, 0, 0, 0, time.UTC) }

func TestWeeklyBookClubStays(t *testing.T) {
	var evs []*event.Event
	for d := 20; d < 27; d++ {
		evs = append(evs, &event.Event{ID: "m" + string(rune('a'+d)), Source: "meetup", Title: "Book Club Night!", HostID: "meetup:readers",
			Host: "Neighborhood Readers", Start: at(d, 19), Series: "Every week on Wednesday", Price: "free", Tags: []string{"rated 4.9 by 232"}})
	}
	c := NewCounts(evs)
	s, why := Score(evs[0], c)
	if s >= Hide {
		t.Fatalf("hid a weekly book club: %d %v", s, why)
	}
}

func TestRunClubStays(t *testing.T) {
	e := &event.Event{ID: "e1", Source: "eventbrite", Title: "Become More Run Club", HostID: "eventbrite:1", Start: at(21, 8), Price: "free"}
	if s, why := Score(e, NewCounts([]*event.Event{e})); s >= Hide {
		t.Fatalf("%d %v", s, why)
	}
}

func TestLongRunHidden(t *testing.T) {
	e := &event.Event{ID: "d1", Source: "do512", Title: "Ice Rodeo", Start: at(20, 10), Series: "Through Jan 03"}
	if s, why := Score(e, NewCounts([]*event.Event{e})); s < Hide {
		t.Fatalf("%d %v", s, why)
	}
}

func TestPromoterShowHidden(t *testing.T) {
	var evs []*event.Event
	for d := 20; d < 24; d++ {
		evs = append(evs, &event.Event{ID: "x" + string(rune('a'+d)), Source: "eventbrite", Title: "Music City Male Revue Strippers Show Austin",
			Venue: "Maggie Mae's", Start: at(d, 20)})
	}
	if s, why := Score(evs[0], NewCounts(evs)); s < Hide {
		t.Fatalf("%d %v", s, why)
	}
}

func TestPitchHidden(t *testing.T) {
	e := &event.Event{ID: "p", Source: "eventbrite", Title: "Free Seminar: Real Estate Investing for Passive Income", HostID: "eventbrite:9", Start: at(21, 18)}
	if s, why := Score(e, NewCounts([]*event.Event{e})); s < Hide {
		t.Fatalf("%d %v", s, why)
	}
}

func TestStripClubIsNotACommunity(t *testing.T) {
	e := &event.Event{ID: "s", Source: "eventbrite", Title: "Avalon Male Strippers | Male Revue Show | Male Strip Club Austin", HostID: "eventbrite:5", Start: at(20, 20)}
	c := NewCounts([]*event.Event{e})
	c.City = "Austin"
	if s, why := Score(e, c); s < Hide {
		t.Fatalf("%d %v", s, why)
	}
}
