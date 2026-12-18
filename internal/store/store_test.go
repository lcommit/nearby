package store

import (
	"testing"
	"time"

	"github.com/lcommit/nearby/internal/event"
	"github.com/lcommit/nearby/internal/place"
)

func TestSnapshotRoundTripAndLock(t *testing.T) {
	t.Setenv("NEARBY_DATA", t.TempDir())
	if _, err := LoadSnapshot(); err == nil {
		t.Fatal("no snapshot yet")
	}
	at := time.Date(2026, 12, 11, 19, 0, 0, 0, time.UTC)
	s := &Snapshot{Place: place.Place{City: "Springfield"}, SyncedAt: at,
		Events: []*event.Event{{ID: "luma:1", Title: "Board Game Night", Start: at}}}
	if err := SaveSnapshot(s); err != nil {
		t.Fatal(err)
	}
	got, err := LoadSnapshot()
	if err != nil || len(got.Events) != 1 || got.Events[0].Title != "Board Game Night" {
		t.Fatalf("%+v %v", got, err)
	}
	release, ok := Lock()
	if !ok {
		t.Fatal("first lock")
	}
	if _, ok := Lock(); ok {
		t.Fatal("second lock while the first is held")
	}
	release()
	if r, ok := Lock(); !ok {
		t.Fatal("lock after release")
	} else {
		r()
	}
}
