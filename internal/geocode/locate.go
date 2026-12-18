package geocode

import (
	"os"
	"slices"
	"strings"

	"github.com/lcommit/nearby/internal/event"
	"github.com/lcommit/nearby/internal/place"
)

// Queries are what to ask about an event without a point, most exact
// first, each with the least radius its answer has: its address (with
// its area when the address has no town), its venue in its town, then
// only its town or area (a circle of at least 2 km).
func Queries(e *event.Event) (qs []string, least []float64) {
	add := func(q string, km float64) {
		q = strings.Trim(strings.Join(strings.Fields(q), " "), " ,")
		if q == "" || len(q) < 4 || slices.Contains(qs, q) {
			return
		}
		qs, least = append(qs, q), append(least, km)
	}
	addr := e.Address
	if strings.HasPrefix(addr, "http") || strings.Contains(addr, "://") {
		addr = ""
	}
	town := ""
	if i := strings.LastIndexByte(addr, ','); i >= 0 {
		town = strings.TrimSpace(addr[i+1:])
	}
	area := e.Area
	if addr != "" {
		if town == "" && area != "" {
			add(addr+", "+area, 0)
		} else {
			add(addr, 0)
		}
	}
	if e.Venue != "" && !strings.EqualFold(e.Venue, addr) {
		switch {
		case town != "":
			add(e.Venue+", "+town, 0)
		case area != "":
			add(e.Venue+", "+area, 0)
		case addr == "":
			add(e.Venue, 0)
		}
	}
	if town != "" {
		add(town, 2)
	}
	if area != "" {
		add(area, 2)
	}
	return qs, least
}

// Locate gives each event without a point (and not online) one, from the
// cache, or, while ask and the budget last, asked: soonest events first.
// An answer counts only inside radiusKm of one of the areas (the first of
// its hits that is). It says how many it placed; it stops asking at the
// first failure to ask (offline, refused).
func (c *Coder) Locate(evs []*event.Event, areas []place.Place, radiusKm float64, budget int, ask bool) int {
	if os.Getenv("NEARBY_GEOCODE") == "off" {
		ask = false
	}
	todo := make([]*event.Event, 0, len(evs))
	for _, e := range evs {
		if e.Lat == 0 && e.Lon == 0 && !e.Online {
			todo = append(todo, e)
		}
	}
	slices.SortStableFunc(todo, func(a, b *event.Event) int { return a.Start.Compare(b.Start) })
	placed := 0
	for _, e := range todo {
		qs, least := Queries(e)
		for i, q := range qs {
			hits, ok := c.Cached(q)
			if !ok {
				if !ask || budget <= 0 {
					break // ask in order, or not at all: a town answer mustn't stand for an address not asked yet
				}
				budget--
				var err error
				if hits, err = c.Lookup(q); err != nil {
					ask = false
					break
				}
			}
			if h, ok := inRange(hits, areas, radiusKm); ok {
				e.Lat, e.Lon, e.ApproxKm = h.Lat, h.Lon, max(h.ApproxKm, least[i])
				placed++
				break
			}
		}
	}
	return placed
}

func inRange(hits []Hit, areas []place.Place, km float64) (Hit, bool) {
	for _, h := range hits {
		for _, a := range areas {
			if a.Lat != 0 && place.Km(a.Lat, a.Lon, h.Lat, h.Lon) <= km {
				return h, true
			}
		}
	}
	return Hit{}, false
}
