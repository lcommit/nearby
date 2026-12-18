package event

import (
	"strings"
	"testing"
	"time"
)

func TestMergeAcrossSites(t *testing.T) {
	tz := time.UTC
	a := &Event{ID: "eventbrite:1", Title: "Singles Chrome Affair", Start: time.Date(2026, 11, 20, 20, 0, 0, 0, tz), URL: "eb", Lat: 1, FirstSeen: time.Date(2026, 11, 1, 0, 0, 0, 0, tz)}
	b := &Event{ID: "allevents:2", Title: "SINGLES CHROME AFFAIR", Start: time.Date(2026, 11, 20, 0, 0, 0, 0, tz), NoTime: true, URL: "ae", FirstSeen: time.Date(2026, 11, 2, 0, 0, 0, 0, tz)}
	c := &Event{ID: "do512:3", Title: "Singles Chrome Affair", Start: time.Date(2026, 11, 27, 20, 0, 0, 0, tz), URL: "do"}
	out := Merge([]*Event{a, b, c})
	if len(out) != 2 {
		t.Fatalf("got %d events", len(out))
	}
	if out[0].ID != "eventbrite:1" || len(out[0].Also) != 1 || out[0].Also[0] != "ae" {
		t.Fatalf("kept %s also %v", out[0].ID, out[0].Also)
	}
	if len(out[0].Postings) != 2 {
		t.Fatalf("postings: %d", len(out[0].Postings))
	}
}

// The folded event keeps the id of its posting seen first, whichever
// posting is richest, so its id holds from sync to sync.
func TestFoldedIDIsFirstSeen(t *testing.T) {
	tz := time.UTC
	at := time.Date(2026, 11, 20, 19, 0, 0, 0, tz)
	old := &Event{ID: "meetup:9", Source: "meetup", Title: "Board Game Night", Start: at, URL: "m", FirstSeen: at.Add(-72 * time.Hour)}
	rich := &Event{ID: "luma:1", Source: "luma", Title: "Board game night!", Start: at.Add(15 * time.Minute), URL: "l",
		Desc: strings.Repeat("games ", 200), Lat: 1, Lon: 1, FirstSeen: at.Add(-time.Hour)}
	out := Merge([]*Event{rich, old})
	if len(out) != 1 || out[0].ID != "meetup:9" || out[0].Source != "luma" {
		t.Fatalf("%d events, id %s, top %s", len(out), out[0].ID, out[0].Source)
	}
	far := &Event{ID: "luma:2", Title: "Board Game Night", Start: at.Add(2 * time.Hour)}
	if len(Merge([]*Event{old, far})) != 2 {
		t.Fatal("two hours apart folded")
	}
}

func TestAllEventsCopyOfEventbrite(t *testing.T) {
	at := time.Date(2026, 11, 20, 19, 0, 0, 0, time.UTC)
	eb := &Event{ID: "eventbrite:1234567890123", Source: "eventbrite", Title: "Jazz in the Park", Start: at}
	ae := &Event{ID: "allevents:https://allevents.in/x/jazz/80001234567890123", Source: "allevents", Title: "Jazz at the park (free)", Start: at}
	if !Auto(ae, eb) {
		t.Fatal("AllEvents' copy of an Eventbrite event should fold")
	}
}

func TestOneLine(t *testing.T) {
	for in, want := range map[string]string{
		"Sun &amp;amp; Ski Sports":     "Sun & Ski Sports",
		"Sun &amp; Ski\n  Sports":      "Sun & Ski Sports",
		"<span>Free</span> every week": "Free every week",
		"plain":                        "plain",
		"R&D lab":                      "R&D lab",
	} {
		if got := OneLine(in); got != want {
			t.Errorf("OneLine(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSortByStartDayOnlyAfterTimed(t *testing.T) {
	tz := time.FixedZone("CST", -6*3600)
	day := time.Date(2026, 11, 22, 0, 0, 0, 0, tz)
	dayOnly := &Event{Title: "day only", Start: day, NoTime: true}
	evening := &Event{Title: "8pm", Start: day.Add(20 * time.Hour)}
	morning := &Event{Title: "7am", Start: day.Add(7 * time.Hour)}
	next := &Event{Title: "next day", Start: day.Add(31 * time.Hour)}
	evs := []*Event{next, dayOnly, evening, morning}
	SortByStart(evs)
	var got []string
	for _, e := range evs {
		got = append(got, e.Title)
	}
	if strings.Join(got, ",") != "7am,8pm,day only,next day" {
		t.Fatalf("order: %v", got)
	}
}
