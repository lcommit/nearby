package sources

import (
	"os"
	"testing"
	"time"
)

func read(t *testing.T, f string) string {
	b, err := os.ReadFile("testdata/" + f)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

var tz, _ = time.LoadLocation("America/Chicago")

func TestMeetup(t *testing.T) {
	evs, err := meetupParse(read(t, "meetup.html"), tz)
	if err != nil || len(evs) < 10 {
		t.Fatalf("%d %v", len(evs), err)
	}
	online := 0
	for _, e := range evs {
		if e.Host == "" || e.URL == "" || e.Start.IsZero() {
			t.Fatalf("incomplete: %+v", e)
		}
		if e.Online {
			online++
		}
	}
	if online == 0 || online == len(evs) {
		t.Fatalf("online %d of %d", online, len(evs))
	}
	for _, e := range evs[:3] {
		t.Logf("%s | %s | %s | %s | going %d | %q | %s", e.Start.Format("Mon 15:04"), e.Title, e.Host, e.Venue, e.Going, e.Series, e.Price)
	}
}

func TestEventbrite(t *testing.T) {
	evs, more, err := eventbriteParse(read(t, "eventbrite.html"), tz)
	if err != nil || len(evs) < 10 || !more {
		t.Fatalf("%d %v %v", len(evs), more, err)
	}
	for _, e := range evs[:3] {
		t.Logf("%s | %s | %s | %v,%v", e.Start.Format("Mon 15:04"), e.Title, e.Venue, e.Lat, e.Lon)
	}
}

func TestDoStuff(t *testing.T) {
	evs := doStuffParse(read(t, "do512.html"), "https://do512.com", "do512", tz)
	if len(evs) < 10 {
		t.Fatalf("%d", len(evs))
	}
	for _, e := range evs[:4] {
		t.Logf("%s-%s | %s | %s | %s | %q | %d | %s | %s", e.Start.Format("Mon 15:04"), e.End.Format("Jan 2"), e.Title, e.Host, e.Venue, e.Series, e.Going, e.Price, e.Category)
	}
}

func TestAllEvents(t *testing.T) {
	n := 0
	for _, x := range LDEvents(read(t, "allevents.html")) {
		if e := x.toEvent("allevents", tz); e != nil {
			n++
			if n < 3 {
				t.Logf("%s %v | %s | %s | %v", e.Start, e.NoTime, e.Title, e.Venue, e.Lat)
			}
		}
	}
	if n < 10 {
		t.Fatal(n)
	}
}

func TestFuncheap(t *testing.T) {
	la, _ := time.LoadLocation("America/Los_Angeles")
	evs := funcheapParse(read(t, "funcheap.html"), la)
	if len(evs) < 10 {
		t.Fatalf("only %d events", len(evs))
	}
	ids := map[string]bool{}
	for _, e := range evs {
		if ids[e.ID] {
			t.Fatalf("%s twice", e.ID)
		}
		ids[e.ID] = true
		if e.Title == "" || e.URL == "" || e.Start.IsZero() {
			t.Fatalf("incomplete: %+v", e)
		}
	}
	for _, e := range evs[:5] {
		t.Logf("%s | %s | %s | %s | %s | %q | %v", e.Start.Format("Mon 15:04"), e.Title, e.Venue, e.Area, e.Price, e.Series, e.Tags)
	}
}

func TestPartiful(t *testing.T) {
	la, _ := time.LoadLocation("America/Los_Angeles")
	evs, err := partifulParse(read(t, "partiful.html"), la)
	if err != nil || len(evs) < 8 {
		t.Fatalf("%d %v", len(evs), err)
	}
	hosted := 0
	for _, e := range evs {
		if e.Start.Location() == time.UTC {
			t.Fatalf("%s left in UTC", e.Title)
		}
		if e.Host != "" {
			hosted++
		}
	}
	if hosted == 0 {
		t.Fatal("no host read from \"hosted by\"")
	}
	for _, e := range evs[:5] {
		t.Logf("%s | %s | %s | %s | %v,%v | going %d", e.Start.Format("Mon Jan 2 15:04"), e.Title, e.Venue, e.Host, e.Lat, e.Lon, e.Going)
	}
}
