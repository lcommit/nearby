package syncer

import (
	"bytes"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lcommit/nearby/internal/config"
	"github.com/lcommit/nearby/internal/event"
	"github.com/lcommit/nearby/internal/fetch"
	"github.com/lcommit/nearby/internal/place"
	"github.com/lcommit/nearby/internal/sources"
	"github.com/lcommit/nearby/internal/store"
)

func TestRestFor(t *testing.T) {
	for n, want := range map[int]time.Duration{0: 6 * time.Hour, 1: 6 * time.Hour, 2: 12 * time.Hour, 3: 24 * time.Hour, 4: 48 * time.Hour, 9: 48 * time.Hour} {
		if got := restFor(n); got != want {
			t.Errorf("restFor(%d) = %s, want %s", n, got, want)
		}
	}
}

func TestKeepAfterANearSync(t *testing.T) {
	now := time.Date(2026, 12, 11, 14, 0, 0, 0, time.UTC)
	near := time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)
	ev := func(id, src string, start time.Time) *event.Event {
		return &event.Event{ID: id, Source: src, Title: id, Start: start, End: start.Add(time.Hour)}
	}
	prev := []*event.Event{
		ev("over", "meetup", now.Add(-3*time.Hour)),
		ev("tonight", "meetup", now.Add(5*time.Hour)),
		ev("next week", "meetup", now.Add(7*24*time.Hour)),
		ev("other site", "luma", now.Add(7*24*time.Hour)),
	}
	ids := func(evs []*event.Event) string {
		var s []string
		for _, e := range evs {
			s = append(s, e.ID)
		}
		return strings.Join(s, ",")
	}
	if got := ids(keep(prev, "meetup", false, false, near, now)); got != "next week" {
		t.Errorf("near: %q", got)
	}
	if got := ids(keep(prev, "meetup", true, false, near, now)); got != "tonight,next week" {
		t.Errorf("failed: %q", got)
	}
	if got := ids(keep(prev, "meetup", false, true, near, now)); got != "" {
		t.Errorf("wide: %q", got)
	}
}

// springfield is a neutral example: the Illinois State Capitol.
var springfield = place.Place{City: "Springfield", Region: "Illinois", Lat: 39.7984, Lon: -89.6544, TZ: "America/Chicago"}

// A whole sync with fake sources: no network, a temporary data folder.
func TestRunFoldsScoresAndRemembersRefusals(t *testing.T) {
	t.Setenv("NEARBY_DATA", t.TempDir())
	t.Setenv("NEARBY_GEOCODE", "off")
	tomorrow := time.Now().Add(24 * time.Hour).Truncate(time.Hour)
	var mu sync.Mutex
	calls := map[string]int{}
	call := func(name string) {
		mu.Lock()
		calls[name]++
		mu.Unlock()
	}
	mk := func(id, src, title string, lat float64) *event.Event {
		return &event.Event{ID: src + ":" + id, Source: src, Title: title, Start: tomorrow, URL: "https://example.com/" + id,
			Lat: lat, Lon: springfield.Lon}
	}
	old := Sources
	t.Cleanup(func() { Sources = old })
	Sources = []sources.Source{
		{Name: "luma", Fetch: func(c sources.Ctx) ([]*event.Event, error) {
			call("luma")
			return []*event.Event{mk("1", "luma", "Board Game Night", springfield.Lat), mk("far", "luma", "Far Away", springfield.Lat+3)}, nil
		}},
		{Name: "meetup", Fetch: func(c sources.Ctx) ([]*event.Event, error) {
			call("meetup")
			return []*event.Event{mk("2", "meetup", "Board game night!", springfield.Lat)}, nil
		}},
		{Name: "eventbrite", Fetch: func(c sources.Ctx) ([]*event.Event, error) {
			call("eventbrite")
			return nil, fetch.Blocked{Status: 429}
		}},
		{Name: "funcheap", Covers: func(p place.Place) bool { return false }, Fetch: func(c sources.Ctx) ([]*event.Event, error) {
			call("funcheap")
			return nil, errors.New("should not be asked")
		}},
	}
	cfg := config.Default()
	cfg.Place = &springfield
	var log bytes.Buffer
	if err := Run(cfg, &log); err != nil {
		t.Fatal(err)
	}
	snap, err := store.LoadSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Events) != 1 || len(snap.Events[0].Postings) != 2 {
		t.Fatalf("want one folded event, got %d: %s", len(snap.Events), log.String())
	}
	if calls["funcheap"] != 0 {
		t.Fatal("a source outside its region was asked")
	}
	// the refusal is remembered: the next sync doesn't ask
	if err := Run(cfg, &log); err != nil {
		t.Fatal(err)
	}
	if calls["eventbrite"] != 1 || calls["luma"] != 2 {
		t.Fatalf("calls %v", calls)
	}
	if st := store.LoadStatus(); st.Running || st.Err != "" {
		t.Fatalf("status %+v", st)
	}
}
