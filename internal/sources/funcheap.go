package sources

import (
	"fmt"
	"github.com/lcommit/nearby/internal/fetch"
	"regexp"
	"strings"
	"time"

	"github.com/lcommit/nearby/internal/event"
	"github.com/lcommit/nearby/internal/place"
)

// Funcheap reads sf.funcheap.com, the Bay Area's hand-picked list of free
// and cheap things to do, a day page at a time. It covers the whole Bay, so
// it's read once a sync however many Bay areas there are.
func Funcheap(c Ctx) ([]*event.Event, error) {
	const host = "sf.funcheap.com"
	if !funcheapCovers(c.Place) || c.DoneHosts[host] {
		return nil, nil
	}
	if c.DoneHosts != nil {
		c.DoneHosts[host] = true
	}
	tz := c.Place.Location()
	now := c.Now.In(tz)
	seen := map[string]*event.Event{}
	var firstErr error
	ok := 0
	for d := 0; d <= c.Days; d++ {
		if !now.AddDate(0, 0, d).Before(c.End()) && d > 0 {
			break // a near sync: today and tomorrow only
		}
		day := now.AddDate(0, 0, d).Format("2006/01/02")
		for p := 1; p <= 4; p++ {
			u := "https://" + host + "/" + day + "/"
			if p > 1 {
				u += fmt.Sprintf("page/%d/", p)
			}
			page, err := c.C.Page(u)
			if err != nil {
				if fetch.IsBlocked(err) {
					return nil, err // the site said no: stop; the sync rests it
				}
				if firstErr == nil {
					firstErr = err
				}
				break
			}
			ok++
			evs := funcheapParse(page, tz)
			for _, e := range evs {
				if within(e, c) {
					seen[e.ID] = e
				}
			}
			// the next-page link is there even past the end ("page 3 of
			// 47971"), so an empty page ends the day too
			if len(evs) == 0 || !strings.Contains(page, day+fmt.Sprintf("/page/%d/", p+1)) {
				break
			}
		}
	}
	if ok == 0 && firstErr != nil {
		return nil, firstErr
	}
	var out []*event.Event
	for _, e := range seen {
		out = append(out, e)
	}
	return out, nil
}

// funcheapCovers: within 100 km of San Francisco.
func funcheapCovers(p place.Place) bool {
	return place.Km(p.Lat, p.Lon, 37.7749, -122.4194) <= 100
}

var (
	fcPost    = regexp.MustCompile(`<(?:div|tr) id="post-(\d+)" class="([^"]*)"`)
	fcDates   = regexp.MustCompile(`data-event-date="([^"]+)" data-event-date-end="([^"]*)"`)
	fcLink    = regexp.MustCompile(`(?s)class="title2? entry-title"[^>]*>\s*<a href="([^"]+)"[^>]*>(.*?)</a>`)
	fcPrice   = regexp.MustCompile(`(?s)(?:class="tt">|&nbsp;&nbsp;)\s*(FREE|\$[\d.,]+)`)
	fcVenue   = regexp.MustCompile(`\|\s*<span>([^<]+)</span>\s*</div>`)
	fcAbout   = regexp.MustCompile(`(?s)</div><p>(.*?)</p>`)
	fcRepeats = regexp.MustCompile(`class="recurring-flag">([^<]+)</span>`)
	fcClass   = regexp.MustCompile(`category-([a-z0-9-]+)`)
	fcRegion  = regexp.MustCompile(`region-([a-z-]+)`)
)

// funcheap's categories that say nothing about what the event is
var fcSkip = map[string]bool{"select-one-location": true, "top-pick": true, "promo-code": true, "in-person": true, "annual-event-2": true}

var fcRegions = map[string]string{
	"san-francisco": "San Francisco", "east-bay": "East Bay", "north-bay": "North Bay",
	"peninsula": "Peninsula", "south-bay": "South Bay",
}

// funcheapParse reads one day page. An event's markup can come in two
// pieces with the same post id (a card, then its row); they're read as one.
func funcheapParse(page string, tz *time.Location) []*event.Event {
	locs := fcPost.FindAllStringSubmatchIndex(page, -1)
	type post struct{ class, body string }
	posts := map[string]*post{}
	var order []string
	for i, l := range locs {
		end := len(page)
		if i+1 < len(locs) {
			end = locs[i+1][0]
		}
		id := page[l[2]:l[3]]
		p := posts[id]
		if p == nil {
			p = &post{class: page[l[4]:l[5]]}
			posts[id] = p
			order = append(order, id)
		}
		p.body += page[l[0]:end]
	}
	var out []*event.Event
	for _, id := range order {
		p := posts[id]
		m := fcLink.FindStringSubmatch(p.body)
		dm := fcDates.FindStringSubmatch(p.body)
		if m == nil || dm == nil {
			continue
		}
		start, err := time.ParseInLocation("2006-01-02 15:04", dm[1], tz)
		if err != nil {
			continue
		}
		e := &event.Event{
			ID: "funcheap:" + id, Source: "funcheap", URL: m[1], Title: plain(m[2]), Start: start,
			Venue: first(fcVenue, p.body), Series: first(fcRepeats, p.body),
		}
		if end, err := time.ParseInLocation("2006-01-02 15:04", dm[2], tz); err == nil && end.After(start) {
			e.End = end
		}
		if a := fcAbout.FindStringSubmatch(p.body); a != nil {
			e.Summary = strings.TrimSuffix(strings.TrimSpace(plain(fcRepeats.ReplaceAllString(a[1], ""))), "...")
		}
		switch pr := first(fcPrice, p.body); {
		case pr == "FREE":
			e.Price = "free"
		case pr != "":
			e.Price = strings.TrimSuffix(pr, ".00")
		}
		e.Area = fcRegions[first(fcRegion, p.class)]
		for _, cm := range fcClass.FindAllStringSubmatch(p.class, -1) {
			cat := cm[1]
			switch {
			case fcSkip[cat]:
			case cat == "sponsored":
				e.Tags = append(e.Tags, "sponsored")
			case strings.HasPrefix(cat, "online"):
				e.Online = !strings.Contains(p.class, "category-in-person")
			default:
				e.Tags = append(e.Tags, strings.ReplaceAll(strings.TrimSuffix(cat, "-event"), "-", " "))
			}
		}
		if len(e.Tags) > 0 && e.Tags[0] != "sponsored" {
			e.Category = e.Tags[0]
		}
		out = append(out, e)
	}
	return out
}
