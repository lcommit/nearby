package sources

import (
	"testing"
	"time"
)

func TestSeriesTime(t *testing.T) {
	tz, err := time.LoadLocation("America/Chicago")
	if err != nil {
		t.Skip("no tzdata")
	}
	// AllEvents page for a weekly ride: series Sep 27 8:00 CDT to Nov 29
	first, _ := time.Parse(time.RFC3339, "2026-09-27T08:00:00-05:00")
	last, _ := time.Parse(time.RFC3339, "2026-11-29T08:00:00-05:00")
	day := time.Date(2026, 11, 22, 0, 0, 0, 0, tz) // after the clocks went back

	got, ok := seriesTime(day, first, last, true, tz)
	want := time.Date(2026, 11, 22, 8, 0, 0, 0, tz)
	if !ok || !got.Equal(want) {
		t.Fatalf("got %v %v, want %v (8:00 local, not 7:00)", got, ok, want)
	}
	if _, ok := seriesTime(time.Date(2026, 12, 6, 0, 0, 0, 0, tz), first, last, true, tz); ok {
		t.Fatal("a day after the series ended matched")
	}
	if _, ok := seriesTime(time.Date(2026, 9, 1, 0, 0, 0, 0, tz), first, last, true, tz); ok {
		t.Fatal("a day before the series began matched")
	}
	if _, ok := seriesTime(day, first, time.Time{}, false, tz); !ok {
		t.Fatal("open-ended series should match")
	}
}
