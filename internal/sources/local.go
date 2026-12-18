package sources

import (
	"fmt"
	"github.com/lcommit/nearby/internal/fetch"
	"html"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/lcommit/nearby/internal/event"
)

// DoStuff are the city sites run by DoStuff Media, all on the same
// software (and so read the same way), by the city they cover.
var DoStuff = map[string]string{
	"austin|TX":        "do512.com",
	"dallas|TX":        "do214.com",
	"fort worth|TX":    "do214.com",
	"houston|TX":       "do713.com",
	"san antonio|TX":   "do210.com",
	"new york|NY":      "donyc.com",
	"brooklyn|NY":      "donyc.com",
	"chicago|IL":       "do312.com",
	"denver|CO":        "do303.com",
	"boulder|CO":       "do303.com",
	"san francisco|CA": "dothebay.com",
	"oakland|CA":       "dothebay.com",
	"berkeley|CA":      "dothebay.com",
	"san jose|CA":      "dothebay.com",
	"seattle|WA":       "do206.com",
	"nashville|TN":     "do615.com",
	"boston|MA":        "do617.com",
	"cambridge|MA":     "do617.com",
}

// LocalHosts are the city sites for a place, plus any from the config.
func LocalHosts(c Ctx) []string {
	var hs []string
	if h, ok := DoStuff[strings.ToLower(c.Place.City)+"|"+c.Place.State]; ok {
		hs = append(hs, h)
	}
	for _, h := range c.Local {
		h = strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(h), "https://"), "http://")
		h = strings.TrimSuffix(h, "/")
		dup := false
		for _, x := range hs {
			dup = dup || x == h
		}
		if h != "" && !dup {
			hs = append(hs, h)
		}
	}
	return hs
}

// Local reads your city's own listings site, day by day.
func Local(c Ctx) ([]*event.Event, error) {
	var hosts []string
	for _, h := range LocalHosts(c) {
		if !c.DoneHosts[h] {
			hosts = append(hosts, h)
		}
		if c.DoneHosts != nil {
			c.DoneHosts[h] = true
		}
	}
	if len(hosts) == 0 {
		return nil, nil
	}
	tz := c.Place.Location()
	now := c.Now.In(tz)
	seen := map[string]*event.Event{}
	var firstErr error
	ok := 0
	for _, h := range hosts {
		name := strings.TrimSuffix(strings.TrimSuffix(h, ".com"), ".org")
		for d := 0; d <= c.Days; d++ {
			day := now.AddDate(0, 0, d)
			if !day.Before(c.End()) && d > 0 {
				break // a near sync: today and tomorrow only
			}
			// today and tomorrow to the last page (142 events on a Friday
			// on dothebay, six pages); later days their first few
			pages := 3
			if d <= 1 {
				pages = max(1, min(15, c.Cap()/25))
			}
			for p := 1; p <= pages; p++ {
				u := fmt.Sprintf("https://%s/events/%s", h, day.Format("2006/01/02"))
				if p > 1 {
					u += "?page=" + strconv.Itoa(p)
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
				evs := doStuffParse(page, "https://"+h, name, tz)
				for _, e := range evs {
					if within(e, c) {
						seen[e.ID] = e
					}
				}
				if len(evs) < 20 || !strings.Contains(page, "page="+strconv.Itoa(p+1)) {
					break
				}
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

var (
	dsSplit     = regexp.MustCompile(`<div class="ds-listing event-card`)
	dsCategory  = regexp.MustCompile(`^\s*ds-event-category-([a-z0-9-]+)`)
	dsPermalink = regexp.MustCompile(`data-permalink="([^"]+)"`)
	dsByline    = regexp.MustCompile(`(?s)class="ds-byline">(.*?)</span>`)
	dsTitle     = regexp.MustCompile(`(?s)class="ds-listing-event-title-text" itemprop="name">(.*?)</span>`)
	dsVenue     = regexp.MustCompile(`(?s)itemprop="location".*?itemprop="name">(.*?)</span>`)
	dsStreet    = regexp.MustCompile(`itemprop="streetAddress" content="([^"]*)"`)
	dsLat       = regexp.MustCompile(`itemprop="latitude" content="([^"]*)"`)
	dsLon       = regexp.MustCompile(`itemprop="longitude" content="([^"]*)"`)
	dsStart     = regexp.MustCompile(`itemprop="startDate" datetime="([^"]*)"`)
	dsEnd       = regexp.MustCompile(`itemprop="endDate" datetime="([^"]*)"`)
	dsGoing     = regexp.MustCompile(`ds-listing-attendee-count"><span class="ds-icon-person ds-icon"></span>\s*(\d+)`)
	dsSeries    = regexp.MustCompile(`(?s)class="ds-listing-series">.*?<span>(.*?)</span>`)
	dsPrice     = regexp.MustCompile(`itemprop="price" content="([^"]*)"`)
)

func first(re *regexp.Regexp, s string) string {
	if m := re.FindStringSubmatch(s); m != nil {
		return strings.TrimSpace(html.UnescapeString(m[1]))
	}
	return ""
}

func doStuffTime(s string, tz *time.Location) (time.Time, bool) {
	for _, f := range []string{"2006-01-02T15:04-0700", "2006-01-02T15:04:05-0700", time.RFC3339} {
		if t, err := time.Parse(f, s); err == nil {
			return t.In(tz), true
		}
	}
	return time.Time{}, false
}

func doStuffParse(page, base, src string, tz *time.Location) []*event.Event {
	parts := dsSplit.Split(page, -1)
	var out []*event.Event
	for _, p := range parts[1:] {
		link := first(dsPermalink, p)
		title := first(dsTitle, p)
		start, ok := doStuffTime(first(dsStart, p), tz)
		if link == "" || title == "" || !ok {
			continue
		}
		e := &event.Event{
			ID: src + ":" + link, Source: src, Title: title, URL: base + link, Start: start,
			Venue: first(dsVenue, p), Address: first(dsStreet, p), Series: first(dsSeries, p),
		}
		if end, ok := doStuffTime(first(dsEnd, p), tz); ok && end.After(start) {
			e.End = end
		}
		if c := first(dsCategory, p); c != "" {
			e.Category = strings.ReplaceAll(c, "-", " ")
		}
		if by := first(dsByline, p); by != "" {
			e.Host = strings.TrimSuffix(strings.TrimSuffix(by, " Presents"), " presents")
			e.HostID = src + ":" + event.Norm(e.Host)
		}
		e.Lat, _ = strconv.ParseFloat(first(dsLat, p), 64)
		e.Lon, _ = strconv.ParseFloat(first(dsLon, p), 64)
		e.Going, _ = strconv.Atoi(first(dsGoing, p))
		if pr := first(dsPrice, p); pr != "" {
			if f, err := strconv.ParseFloat(pr, 64); err == nil {
				if f == 0 {
					e.Price = "free"
				} else {
					e.Price = fmt.Sprintf("$%.0f", f)
				}
			}
		}
		out = append(out, e)
	}
	return out
}
