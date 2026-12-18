// Package store keeps nearby's files in its data folder ($NEARBY_DATA,
// else $XDG_DATA_HOME/nearby, else ~/.local/share/nearby): the last
// snapshot of events a sync wrote, the sync's status while it runs, what
// it remembers about each source, and the geocoder's cache.
package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"github.com/lcommit/nearby/internal/event"
	"github.com/lcommit/nearby/internal/place"
)

// Dir is the data folder.
func Dir() string {
	if d := os.Getenv("NEARBY_DATA"); d != "" {
		return d
	}
	d := os.Getenv("XDG_DATA_HOME")
	if d == "" {
		h, _ := os.UserHomeDir()
		d = filepath.Join(h, ".local", "share")
	}
	return filepath.Join(d, "nearby")
}

func path(name string) string { return filepath.Join(Dir(), name) }

func EventsPath() string  { return path("events.json") }
func StatusPath() string  { return path("status.json") }
func SourcesPath() string { return path("sources.json") }
func LogPath() string     { return path("sync.log") }

// GeocodePath is the cache of the geocoder's answers.
func GeocodePath() string { return path("geocode.json") }

// SourceResult is how one source did in a sync.
type SourceResult struct {
	N    int    `json:"n"`
	Err  string `json:"err,omitempty"`
	Took string `json:"took"`
	Kept int    `json:"kept,omitempty"` // events kept from the last sync because this one failed
	Note string `json:"note,omitempty"` // why it wasn't asked this time ("resting until 9:40pm")
}

// SourceState is what nearby remembers about a site between syncs, so it
// asks touchy sites less often and leaves one alone after it says no.
type SourceState struct {
	LastOK    time.Time `json:"last_ok,omitzero"`
	RestUntil time.Time `json:"rest_until,omitzero"`
	Rests     int       `json:"rests,omitempty"` // blocks in a row
	// Fails is syncs in a row that got nothing back (not a block: an
	// error or an empty answer); RetryAt is when to try again, doubling
	// from 25 minutes to 6 hours, so a broken source isn't re-read (in
	// full) every sync.
	Fails   int       `json:"fails,omitempty"`
	RetryAt time.Time `json:"retry_at,omitzero"`
	// LastWide is the last sync that read the whole window, not only
	// today and tomorrow.
	LastWide time.Time `json:"last_wide,omitzero"`
}

// LoadSourceStates reads sources.json (empty when there's none).
func LoadSourceStates() map[string]SourceState {
	m := map[string]SourceState{}
	readJSON(SourcesPath(), &m)
	return m
}

// SaveSourceStates writes sources.json.
func SaveSourceStates(m map[string]SourceState) error { return writeJSON(SourcesPath(), m) }

// Snapshot is what a sync found.
type Snapshot struct {
	Place    place.Place             `json:"place"`
	SyncedAt time.Time               `json:"synced_at"`
	Sources  map[string]SourceResult `json:"sources"`
	Events   []*event.Event          `json:"events"`
}

// Status is the sync, while it runs and after.
type Status struct {
	Running  bool      `json:"running"`
	PID      int       `json:"pid"`
	Started  time.Time `json:"started"`
	Finished time.Time `json:"finished,omitzero"`
	Doing    string    `json:"doing,omitempty"`
	Err      string    `json:"err,omitempty"`
}

func readJSON(p string, v any) error {
	b, err := os.ReadFile(p)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// writeJSON writes atomically, so the app never reads half a file.
func writeJSON(p string, v any) error {
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(v, "", " ")
	if err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// LoadSnapshot reads the last sync's events.
func LoadSnapshot() (*Snapshot, error) {
	var s Snapshot
	if err := readJSON(EventsPath(), &s); err != nil {
		return nil, err
	}
	return &s, nil
}

// SaveSnapshot writes them.
func SaveSnapshot(s *Snapshot) error { return writeJSON(EventsPath(), s) }

// LoadStatus reads the sync's status.
func LoadStatus() Status {
	var s Status
	readJSON(StatusPath(), &s)
	return s
}

// SaveStatus writes it.
func SaveStatus(s Status) error { return writeJSON(StatusPath(), s) }
