package sources

import (
	"testing"
	"time"
)

func TestLDTimeUTCIsLocal(t *testing.T) {
	la, _ := time.LoadLocation("America/Los_Angeles")
	for in, want := range map[string]string{
		"2026-12-12T09:00:00+00:00": "2026-12-12 09:00 PST", // AllEvents: local time marked UTC
		"2026-12-12T09:00:00Z":      "2026-12-12 09:00 PST",
		"2026-12-12T09:00:00-08:00": "2026-12-12 09:00 PST",
		"2026-12-12T09:00:00-05:00": "2026-12-12 06:00 PST", // a real offset is kept
		"2026-12-12T09:00:00":       "2026-12-12 09:00 PST",
	} {
		got, noTime, ok := ldTime(in, la)
		if !ok || noTime || got.Format("2006-01-02 15:04 MST") != want {
			t.Errorf("ldTime(%q) = %s, want %s", in, got.Format("2006-01-02 15:04 MST"), want)
		}
	}
}
