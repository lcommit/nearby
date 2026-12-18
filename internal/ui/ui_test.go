package ui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/lcommit/nearby/internal/config"
	"github.com/lcommit/nearby/internal/event"
	"github.com/lcommit/nearby/internal/place"
	"github.com/lcommit/nearby/internal/store"
)

var chicago, _ = time.LoadLocation("America/Chicago")

// Friday Dec 11 2026, 2 pm in Chicago.
var now = time.Date(2026, 12, 11, 14, 0, 0, 0, chicago)

func fixture(t *testing.T) *Model {
	t.Helper()
	t.Setenv("NEARBY_DATA", t.TempDir())
	here := place.Place{City: "Chicago", Region: "Illinois", State: "IL", Country: "US", Lat: 41.8837, Lon: -87.6319, TZ: "America/Chicago"}
	at := func(days, hour int) time.Time { return time.Date(2026, 12, 11+days, hour, 0, 0, 0, chicago) }
	evs := []*event.Event{
		{ID: "luma:1", Source: "luma", Title: "Board Game Night", Start: at(0, 19), Venue: "Public Library", Price: "free", URL: "https://example.com/1",
			Host: "Game Night Crew", Desc: "Bring a game or learn one.", Also: []string{"https://example.com/1b"},
			Postings: []*event.Event{{ID: "luma:1", Source: "luma", URL: "https://example.com/1"}, {ID: "meetup:1", Source: "meetup", URL: "https://example.com/1b"}}},
		{ID: "meetup:2", Source: "meetup", Title: "Saturday Trail Walk", Start: at(1, 9), Venue: "Lakefront Trail", URL: "https://example.com/2"},
		{ID: "eventbrite:3", Source: "eventbrite", Title: "Open Mic Night", Start: at(4, 20), Price: "$10", URL: "https://example.com/3"},
		{ID: "eventbrite:4", Source: "eventbrite", Title: "Wealth Building Seminar", Start: at(1, 18), Promo: 5, Why: []string{"+3 a sales pitch"}, URL: "https://example.com/4"},
		{ID: "luma:5", Source: "luma", Title: "Last Week's Party", Start: at(-7, 20), URL: "https://example.com/5"},
	}
	if err := store.SaveSnapshot(&store.Snapshot{Place: here, SyncedAt: now.Add(-time.Hour), Events: evs,
		Sources: map[string]store.SourceResult{"luma": {N: 2}, "meetup": {N: 1}}}); err != nil {
		t.Fatal(err)
	}
	cfg := config.Default()
	cfg.Place = &here
	m := New(cfg)
	m.now = func() time.Time { return now }
	m.refilter()
	m.w, m.h = 100, 30
	return m
}

func press(m *Model, keys ...string) {
	for _, k := range keys {
		m.key(k)
	}
}

func render(m *Model) string { return ansi.Strip(m.View().Content) }

func TestListGroupsByDayAndHidesPromoAndPast(t *testing.T) {
	m := fixture(t)
	s := render(m)
	for _, want := range []string{"Today · Fri Dec 11", "Tomorrow · Sat Dec 12", "Tuesday Dec 15", "Board Game Night", "Open Mic Night", "? help"} {
		if !strings.Contains(s, want) {
			t.Errorf("list lacks %q:\n%s", want, s)
		}
	}
	for _, bad := range []string{"Wealth Building", "Last Week"} {
		if strings.Contains(s, bad) {
			t.Errorf("list shows %q", bad)
		}
	}
	press(m, "p")
	if !strings.Contains(render(m), "Wealth Building") {
		t.Error("p should show promotional events")
	}
}

func TestFilters(t *testing.T) {
	m := fixture(t)
	press(m, "t", "2") // today
	if len(m.evs) != 1 || m.evs[0].ID != "luma:1" {
		t.Fatalf("today: %d", len(m.evs))
	}
	press(m, "t", "3") // tomorrow (Saturday), the promotional one hidden
	if len(m.evs) != 1 || m.evs[0].ID != "meetup:2" {
		t.Fatalf("tomorrow: %v", m.evs)
	}
	press(m, "t", "4") // weekend: Fri 5pm to Sunday
	if len(m.evs) != 2 {
		t.Fatalf("weekend: %d", len(m.evs))
	}
	press(m, "t")
	if !strings.Contains(render(m), "Pick dates") {
		t.Fatalf("t should open the picker:\n%s", render(m))
	}
	press(m, "esc")
	if m.picking || len(m.evs) != 2 {
		t.Fatalf("esc should close the picker and change nothing")
	}
	press(m, "t", "7", "d", "e", "c", "space", "1", "5", "enter") // one day
	if len(m.evs) != 1 || m.evs[0].Title != "Open Mic Night" || m.f.Label() != "Dec 15" {
		t.Fatalf("dec 15: %v %q", m.evs, m.f.Label())
	}
	press(m, "t", "7", "1", "2", "/", "1", "2", "-", "1", "5", "enter") // a span
	if len(m.evs) != 2 || m.f.Label() != "Dec 12–15" || !strings.Contains(render(m), "Dec 12–15") {
		t.Fatalf("12/12-15: %d %q", len(m.evs), m.f.Label())
	}
	press(m, "t", "7", "n", "o", "p", "e", "enter")
	if !m.dating || !strings.Contains(render(m), "isn't a date") {
		t.Fatalf("a bad date should say so and stay in the box:\n%s", render(m))
	}
	press(m, "esc", "esc", "t", "k", "k", "j", "enter") // the cursor moves: Next 30 days
	if m.f.When != Month {
		t.Fatalf("k k j enter from Dates should be Next 30 days, got %v", m.f.When)
	}
	press(m, "t", "1", "f") // any time, free only
	if m.f.When != All || len(m.evs) != 1 {
		t.Fatalf("free: %d (when %v)", len(m.evs), m.f.When)
	}
	press(m, "f", "/", "o", "p", "e", "n", "enter")
	if len(m.evs) != 1 || m.evs[0].Title != "Open Mic Night" {
		t.Fatalf("search: %v", m.evs)
	}
	press(m, "esc")
	if len(m.evs) != 3 {
		t.Fatalf("esc should clear the search: %d", len(m.evs))
	}
	press(m, "l") // the first lens: Tech
	if m.f.Lens != "Tech" {
		t.Fatalf("lens %q", m.f.Lens)
	}
}

func TestDetailOpenAndBack(t *testing.T) {
	m := fixture(t)
	var opened string
	old := OpenURL
	OpenURL = func(u string) error { opened = u; return nil }
	t.Cleanup(func() { OpenURL = old })
	press(m, "enter")
	s := render(m)
	for _, want := range []string{"Board Game Night", "Game Night Crew", "free", "Bring a game", "https://example.com/1", "https://example.com/1b", "? help"} {
		if !strings.Contains(s, want) {
			t.Errorf("detail lacks %q:\n%s", want, s)
		}
	}
	press(m, "o")
	if opened != "https://example.com/1" {
		t.Fatalf("opened %q", opened)
	}
	press(m, "?")
	if !strings.Contains(render(m), "this help") {
		t.Fatal("? should show help")
	}
	press(m, "esc", "esc")
	if m.screen != listScreen {
		t.Fatal("esc should go back to the list")
	}
	if cmd := m.key("q"); cmd == nil {
		t.Fatal("q should quit")
	} else if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatal("q should quit")
	}
}

func TestSyncInBackground(t *testing.T) {
	m := fixture(t)
	old := SyncFunc
	ran := false
	SyncFunc = func(config.Config) error { ran = true; return nil }
	t.Cleanup(func() { SyncFunc = old })
	cmd := m.key("s")
	if cmd == nil || !m.syncing {
		t.Fatal("s should start a sync")
	}
	m.Update(cmd())
	if !ran || m.syncing {
		t.Fatal("the sync should run and finish")
	}
}

func TestFooterFitsAndEndsInHelp(t *testing.T) {
	m := fixture(t)
	t.Cleanup(func() {
		if listHints[len(listHints)-1][0] != "q" {
			t.Error("footer changed listHints")
		}
	})
	for _, w := range []int{20, 40, 60, 200, 30, 200} {
		m.w = w
		f := ansi.Strip(m.footer(listHints))
		if ansi.StringWidth(f) > w || !strings.HasSuffix(f, "? help") || strings.Count(f, "? help") != 1 {
			t.Errorf("width %d: %q", w, f)
		}
	}
}

func TestEmptyFirstRun(t *testing.T) {
	t.Setenv("NEARBY_DATA", t.TempDir())
	m := New(config.Default())
	m.w, m.h = 80, 20
	if s := render(m); !strings.Contains(s, "No events yet") {
		t.Fatalf("%s", s)
	}
}

func TestParseDates(t *testing.T) {
	// now: Fri Dec 11 2026, Chicago
	day := func(y int, mo time.Month, d int) time.Time { return time.Date(y, mo, d, 0, 0, 0, 0, chicago) }
	cases := []struct {
		in       string
		from, to time.Time
	}{
		{"dec 20", day(2026, 12, 20), day(2026, 12, 21)},
		{"December 20th", day(2026, 12, 20), day(2026, 12, 21)},
		{"12/20", day(2026, 12, 20), day(2026, 12, 21)},
		{"2026-12-20", day(2026, 12, 20), day(2026, 12, 21)},
		{"dec 20 - 27", day(2026, 12, 20), day(2026, 12, 28)},
		{"dec 20-27", day(2026, 12, 20), day(2026, 12, 28)},
		{"12/20-12/27", day(2026, 12, 20), day(2026, 12, 28)},
		{"dec 28 to jan 3", day(2026, 12, 28), day(2027, 1, 4)},
		{"2026-12-20 to 2026-12-27", day(2026, 12, 20), day(2026, 12, 28)},
		{"jan 3", day(2027, 1, 3), day(2027, 1, 4)},      // already past this year: next year's
		{"dec 11", day(2026, 12, 11), day(2026, 12, 12)}, // today
	}
	for _, c := range cases {
		from, to, err := ParseDates(c.in, now, chicago)
		if err != nil || !from.Equal(c.from) || !to.Equal(c.to) {
			t.Errorf("%q: %v %v %v, want %v %v", c.in, from, to, err, c.from, c.to)
		}
	}
	for _, bad := range []string{"", "nope", "feb 30", "13/40", "dec 27 - dec 20", "smarch 3"} {
		if _, _, err := ParseDates(bad, now, chicago); err == nil {
			t.Errorf("%q should be an error", bad)
		}
	}
}

func TestDismiss(t *testing.T) {
	m := fixture(t)
	if len(m.evs) != 3 {
		t.Fatalf("start: %d", len(m.evs))
	}
	first := m.evs[0].ID
	press(m, "x")
	if len(m.evs) != 2 || m.evs[0].ID == first {
		t.Fatalf("x should take the event out: %v", m.evs)
	}
	if !strings.Contains(render(m), "1 dismissed") {
		t.Errorf("the header should count it:\n%s", render(m))
	}
	// it's kept on disk for the next start
	if d := store.LoadDismissed(now); len(d) != 1 {
		t.Fatalf("dismissed.json: %v", d)
	}
	press(m, "u")
	if len(m.evs) != 3 || m.evs[m.cur].ID != first {
		t.Fatalf("u should bring it back, selected: %v", m.evs)
	}
	press(m, "u")
	if len(m.evs) != 3 {
		t.Fatal("a second u has nothing to undo")
	}
	press(m, "x", "X")
	if len(m.evs) != 3 || !strings.Contains(render(m), "✕ ") || !strings.Contains(render(m), "+1 dismissed") {
		t.Fatalf("X should show dismissed ones, marked:\n%s", render(m))
	}
	for i, e := range m.evs {
		if e.ID == first {
			m.cur = i
		}
	}
	press(m, "x", "X") // x on a dismissed one brings it back
	if len(m.evs) != 3 || len(m.dismissed) != 0 {
		t.Fatalf("x on a dismissed event should bring it back: %d %v", len(m.evs), m.dismissed)
	}
}

func TestDismissedForgottenAfterTheEvent(t *testing.T) {
	t.Setenv("NEARBY_DATA", t.TempDir())
	d := store.Dismissed{
		"old":  {Title: "Old", Ends: now.Add(-48 * time.Hour)},
		"soon": {Title: "Soon", Ends: now.Add(time.Hour)},
	}
	if err := d.Save(); err != nil {
		t.Fatal(err)
	}
	got := store.LoadDismissed(now)
	if _, ok := got["old"]; ok || len(got) != 1 {
		t.Fatalf("an event over for a day should be forgotten: %v", got)
	}
}
