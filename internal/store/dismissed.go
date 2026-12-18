package store

import "time"

// Dismissed are the events you put out of your list (x in the app), by
// event id. They stay on this computer, they never change what `nearby
// publish` puts out, and each one is forgotten a day after its event ends.
type Dismissed map[string]DismissedEvent

// DismissedEvent is one dismissal: the title (so the file reads on its
// own), when you dismissed it, and when its event ends.
type DismissedEvent struct {
	Title string    `json:"title"`
	At    time.Time `json:"at"`
	Ends  time.Time `json:"ends"`
}

func DismissedPath() string { return path("dismissed.json") }

// LoadDismissed reads the dismissals, without the ones whose events ended
// more than a day before now. A missing or unreadable file is none.
func LoadDismissed(now time.Time) Dismissed {
	d := Dismissed{}
	_ = readJSON(DismissedPath(), &d)
	for id, x := range d {
		if !x.Ends.IsZero() && x.Ends.Add(24*time.Hour).Before(now) {
			delete(d, id)
		}
	}
	return d
}

// Save writes the dismissals.
func (d Dismissed) Save() error { return writeJSON(DismissedPath(), d) }
