package event

import (
	"regexp"
	"strings"
	"time"
)

// Matching: are two postings one real event? Auto folds without asking:
// the two start within 30 minutes (or one gave only the day, and it's the
// other's day), and their titles squeezed to letters and digits are equal,
// or one contains the other (both 12 letters or more). AllEvents re-lists
// Eventbrite's events with Eventbrite's id inside its own; such a pair
// folds too, whenever the times agree. When in doubt, two postings stay
// two events.

// SameWithin is how far apart two postings of one event may start.
const SameWithin = 30 * time.Minute

// Auto says whether a and b are one event: the same title at the same
// time, or AllEvents' copy of an Eventbrite event.
func Auto(a, b *Event) bool {
	if !closeInTime(a, b) {
		return false
	}
	if embeddedID(a, b) || embeddedID(b, a) {
		return true
	}
	na, nb := Norm(a.Title), Norm(b.Title)
	return na == nb || len(na) >= 12 && len(nb) >= 12 && (strings.Contains(na, nb) || strings.Contains(nb, na))
}

func closeInTime(a, b *Event) bool {
	d := a.Start.Sub(b.Start)
	if d < 0 {
		d = -d
	}
	return d <= SameWithin || sameDayNoTime(a, b)
}

// embeddedID: a is AllEvents' copy of b, an Eventbrite event: AllEvents'
// id ends with Eventbrite's.
func embeddedID(a, b *Event) bool {
	if a.Source != "allevents" || b.Source != "eventbrite" {
		return false
	}
	id := strings.TrimPrefix(b.ID, "eventbrite:")
	if !digits.MatchString(id) {
		return false
	}
	tail := a.ID
	if i := strings.LastIndex(tail, "/"); i >= 0 {
		tail = tail[i+1:]
	}
	return len(tail) > len(id) && strings.HasSuffix(tail, id)
}

var digits = regexp.MustCompile(`\d{10,}`)
