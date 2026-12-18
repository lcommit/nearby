package event

import (
	"cmp"
	"slices"
	"sort"
	"strings"
	"time"
)

// One real event, however many sites and groups posted it, is one Event:
// the richest posting's fields on top (with a point, a description and a
// count of RSVPs filled in from the others), Also listing the other
// postings' URLs, and Postings keeping every posting whole.
//
// Its id is the id of the posting first seen (ties: the smaller id), so
// it stays the same from sync to sync while that posting is listed.

// AllPostings are e's postings: e.Postings, or e itself when it was
// posted once.
func (e *Event) AllPostings() []*Event {
	if len(e.Postings) > 0 {
		return e.Postings
	}
	return []*Event{e}
}

// Merge folds the postings of one event into one, as Auto says. Input
// that is already folded (an event kept from the last snapshot) is taken
// apart into its postings first.
func Merge(evs []*Event) []*Event {
	var ps []*Event
	byID := map[string]bool{}
	for _, e := range evs {
		for _, p := range e.AllPostings() {
			if byID[p.ID] {
				continue
			}
			byID[p.ID] = true
			ps = append(ps, p)
		}
	}
	sort.SliceStable(ps, func(i, j int) bool { return ps[i].Start.Before(ps[j].Start) })
	var groups [][]*Event
	for _, e := range ps {
		joined := false
		for k := len(groups) - 1; k >= 0 && !joined; k-- {
			g := groups[k]
			if e.Start.Sub(g[0].Start) > 25*time.Hour {
				break
			}
			for _, p := range g {
				if Auto(e, p) {
					groups[k] = append(g, e)
					joined = true
					break
				}
			}
		}
		if !joined {
			groups = append(groups, []*Event{e})
		}
	}
	out := make([]*Event, 0, len(groups))
	for _, g := range groups {
		out = append(out, fold(g))
	}
	return out
}

// fold makes one event of its postings.
func fold(ps []*Event) *Event {
	if len(ps) == 1 {
		p := ps[0]
		p.Postings = nil
		return p
	}
	ps = slices.Clone(ps)
	slices.SortStableFunc(ps, func(a, b *Event) int {
		if c := cmp.Compare(richness(b), richness(a)); c != 0 {
			return c
		}
		if c := firstSeenCmp(a, b); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	posts := make([]*Event, len(ps))
	for i, p := range ps {
		c := *p
		c.Postings, c.Also, c.Promo, c.Why = nil, nil, 0, nil
		posts[i] = &c
	}
	best := *posts[0]
	c := &best
	id := posts[0]
	for _, p := range posts[1:] {
		c.Also = appendNew(c.Also, p.URL)
		if c.Going < p.Going {
			c.Going = p.Going
		}
		if c.Lat == 0 && p.Lat != 0 {
			c.Lat, c.Lon, c.ApproxKm = p.Lat, p.Lon, p.ApproxKm
		}
		if c.Desc == "" {
			c.Desc = p.Desc
		}
		if c.Summary == "" {
			c.Summary = p.Summary
		}
		if c.Series == "" {
			c.Series = p.Series
		}
		if !p.FirstSeen.IsZero() && (c.FirstSeen.IsZero() || p.FirstSeen.Before(c.FirstSeen)) {
			c.FirstSeen = p.FirstSeen
		}
		if d := firstSeenCmp(p, id); d < 0 || d == 0 && p.ID < id.ID {
			id = p
		}
	}
	c.ID = id.ID
	c.Postings = posts
	return c
}

func firstSeenCmp(a, b *Event) int {
	switch {
	case a.FirstSeen.Equal(b.FirstSeen):
		return 0
	case a.FirstSeen.IsZero():
		return 1
	case b.FirstSeen.IsZero():
		return -1
	}
	return a.FirstSeen.Compare(b.FirstSeen)
}
