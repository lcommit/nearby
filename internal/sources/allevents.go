package sources

import (
	"encoding/json"
	"fmt"
	"github.com/lcommit/nearby/internal/fetch"
	"html"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/lcommit/nearby/internal/event"
)

var ldRe = regexp.MustCompile(`(?s)<script[^>]*type="application/ld\+json"[^>]*>(.*?)</script>`)

type ldEvent struct {
	Type        any    `json:"@type"`
	Name        string `json:"name"`
	Description string `json:"description"`
	StartDate   string `json:"startDate"`
	EndDate     string `json:"endDate"`
	URL         string `json:"url"`
	Status      string `json:"eventStatus"`
	Location    *struct {
		Name    string `json:"name"`
		Address any    `json:"address"`
		Geo     *struct {
			Lat any `json:"latitude"`
			Lon any `json:"longitude"`
		} `json:"geo"`
	} `json:"location"`
	Organizer any `json:"organizer"`
	Offers    any `json:"offers"`
}

// LDEvents are the schema.org Events in a page's JSON-LD.
func LDEvents(page string) []ldEvent {
	var out []ldEvent
	for _, m := range ldRe.FindAllStringSubmatch(page, -1) {
		raw := strings.TrimSpace(m[1])
		var list []ldEvent
		if json.Unmarshal([]byte(raw), &list) == nil {
			out = append(out, list...)
			continue
		}
		var one ldEvent
		if json.Unmarshal([]byte(raw), &one) == nil {
			out = append(out, one)
		}
	}
	var evs []ldEvent
	for _, e := range out {
		if t, _ := e.Type.(string); strings.HasSuffix(t, "Event") && e.Name != "" {
			evs = append(evs, e)
		}
	}
	return evs
}

func num(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case string:
		f, _ := strconv.ParseFloat(x, 64)
		return f
	}
	return 0
}

// ldTime reads a schema.org date: a day, or a day and time. AllEvents
// writes the local time with a +00:00 offset ("09:00:00+00:00" for 9 am
// PST, as its own page says), so a UTC time is read as local wall time.
func ldTime(s string, tz *time.Location) (time.Time, bool, bool) {
	for _, f := range []string{time.RFC3339, "2006-01-02T15:04:05", "2006-01-02T15:04-0700", "2006-01-02T15:04"} {
		if t, err := time.ParseInLocation(f, s, tz); err == nil {
			if _, off := t.Zone(); off == 0 && t.Location() != tz {
				y, mo, d := t.Date()
				t = time.Date(y, mo, d, t.Hour(), t.Minute(), t.Second(), 0, tz)
			}
			return t.In(tz), false, true
		}
	}
	if t, err := time.ParseInLocation("2006-01-02", s, tz); err == nil {
		return t, true, true
	}
	return time.Time{}, false, false
}

func (x ldEvent) toEvent(src string, tz *time.Location) *event.Event {
	start, noTime, ok := ldTime(x.StartDate, tz)
	if !ok || strings.Contains(x.Status, "Cancelled") {
		return nil
	}
	e := &event.Event{ID: src + ":" + x.URL, Source: src, Title: strings.TrimSpace(html.UnescapeString(x.Name)), URL: x.URL,
		Start: start, NoTime: noTime, Summary: plain(x.Description)}
	if end, endNoTime, ok := ldTime(x.EndDate, tz); ok {
		if endNoTime {
			end = end.Add(24*time.Hour - time.Minute)
		}
		if end.After(start) {
			e.End = end
		}
	}
	if l := x.Location; l != nil {
		e.Venue = l.Name
		switch a := l.Address.(type) {
		case string:
			e.Address = a
		case map[string]any:
			s, _ := a["streetAddress"].(string)
			e.Address = s
		}
		if l.Geo != nil {
			e.Lat, e.Lon = num(l.Geo.Lat), num(l.Geo.Lon)
		}
	}
	switch o := x.Organizer.(type) {
	case map[string]any:
		e.Host, _ = o["name"].(string)
	case []any:
		if len(o) > 0 {
			if m, ok := o[0].(map[string]any); ok {
				e.Host, _ = m["name"].(string)
			}
		}
	}
	if e.Host != "" {
		e.HostID = src + ":" + event.Norm(e.Host)
	}
	return e
}

// AllEvents reads allevents.in's listings for your city: its today and
// tomorrow lists paged to the end every sync; on a wide sync also the
// all-dates list and a search for each lens's words.
func AllEvents(c Ctx) ([]*event.Event, error) {
	city := dashed(c.Place.City)
	type list struct {
		path  string
		pages int // read until a page brings nothing new, at most this many
	}
	deep := max(1, min(15, c.Cap()/12))
	lists := []list{{"today", deep}, {"tomorrow", deep}}
	if c.Wide {
		lists = append(lists, list{"all", 3})
		for _, t := range c.Terms {
			if !c.Primary {
				break // the words once, for where you are (as Meetup and Eventbrite do)
			}
			lists = append(lists, list{dashed(t), 1})
		}
	}
	tz := c.Place.Location()
	seen := map[string]*event.Event{}
	var firstErr error
	ok := 0
	for _, l := range lists {
		for p := 1; p <= l.pages; p++ {
			u := "https://allevents.in/" + city + "/" + l.path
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
			fresh := 0
			for _, e := range allEventsParse(page, tz) {
				if !within(e, c) {
					continue
				}
				old, dup := seen[e.ID]
				if !dup {
					fresh++
				}
				if !dup || old.NoTime && !e.NoTime {
					seen[e.ID] = e // a time from one page isn't lost to another without
				}
			}
			if fresh == 0 {
				break // past the end: the site repeats or shows nothing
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
	// at most two minutes of this: when the site makes us use the browser,
	// each page takes seconds
	timed, until := 0, time.Now().Add(2*time.Minute)
	for _, e := range out {
		if e.NoTime && e.Start.Before(c.Now.Add(72*time.Hour)) && timed < 15 && time.Now().Before(until) {
			timed++
			fillTime(c, e)
		}
	}
	return out, nil
}

// allEventsParse reads a listing page: the schema.org events, with the
// clock times their JSON-LD leaves out taken from the page's own event
// list (events_data), which has them.
func allEventsParse(page string, tz *time.Location) []*event.Event {
	times := allEventsTimes(page, tz)
	var out []*event.Event
	for _, x := range LDEvents(page) {
		e := x.toEvent("allevents", tz)
		if e == nil {
			continue
		}
		if t, ok := times[strings.TrimSuffix(e.URL, "/")]; ok && e.NoTime && t[0].Format("2006-01-02") == e.Start.Format("2006-01-02") {
			e.Start, e.NoTime, e.End = t[0], false, time.Time{}
			if t[1].After(t[0]) {
				e.End = t[1]
			}
		}
		out = append(out, e)
	}
	return out
}

var aeListRe = regexp.MustCompile(`_this\.(?:events|long_live_events|promoted_events)_data = `)

// allEventsTimes are the start and end of each event in the page's
// events_data lists, by event URL. The times are unix seconds of the local
// wall time read as UTC (7 pm shows as 19:00 UTC), as on the event pages.
func allEventsTimes(page string, tz *time.Location) map[string][2]time.Time {
	out := map[string][2]time.Time{}
	wall := func(s string) time.Time {
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil || n <= 0 {
			return time.Time{}
		}
		u := time.Unix(n, 0).UTC()
		return time.Date(u.Year(), u.Month(), u.Day(), u.Hour(), u.Minute(), 0, 0, tz)
	}
	for _, m := range aeListRe.FindAllStringIndex(page, -1) {
		var list []struct {
			URL   string `json:"event_url"`
			Start any    `json:"start_time"`
			End   any    `json:"end_time"`
		}
		dec := json.NewDecoder(strings.NewReader(page[m[1]:]))
		dec.UseNumber() // the times come as strings or numbers
		if dec.Decode(&list) != nil {
			continue
		}
		for _, x := range list {
			st := wall(fmt.Sprint(x.Start))
			if x.URL == "" || st.IsZero() {
				continue
			}
			out[strings.TrimSuffix(x.URL, "/")] = [2]time.Time{st, wall(fmt.Sprint(x.End))}
		}
	}
	return out
}

// fillTime reads an event's own page for the time its listing left out.
// A one-off event's page has the same day with a time. A repeating one
// (weekly runs and rides) gives the whole series instead, e.g. Sep 27 8:00
// to Nov 29: when that range covers the listing's day, its clock time is
// the time on that day.
func fillTime(c Ctx, e *event.Event) {
	page, err := c.C.Page(e.URL)
	if err != nil {
		return
	}
	tz := c.Place.Location()
	for _, x := range LDEvents(page) {
		t, noTime, ok := ldTime(x.StartDate, tz)
		if !ok || noTime {
			continue
		}
		end, endNoTime, endOK := ldTime(x.EndDate, tz)
		if t.Format("2006-01-02") == e.Start.Format("2006-01-02") {
			e.Start, e.NoTime = t, false
			if endOK && !endNoTime && end.After(t) {
				e.End = end
			} else {
				e.End = time.Time{}
			}
		} else if st, ok := seriesTime(e.Start, t, end, endOK, tz); ok {
			e.Start, e.NoTime, e.End = st, false, time.Time{}
		} else {
			continue
		}
		if d := plain(x.Description); len(d) > len(e.Summary) {
			e.Desc = d
		}
		return
	}
}

// seriesTime is day (a date-only listing) at the clock time of a series
// running from first to last, if day falls within it.
func seriesTime(day, first, last time.Time, lastOK bool, tz *time.Location) (time.Time, bool) {
	y, m, d := day.In(tz).Date()
	dayStart := time.Date(y, m, d, 0, 0, 0, 0, tz)
	fy, fm, fd := first.In(tz).Date()
	if dayStart.Before(time.Date(fy, fm, fd, 0, 0, 0, 0, tz)) {
		return time.Time{}, false
	}
	if lastOK {
		ly, lm, ld := last.In(tz).Date()
		if dayStart.After(time.Date(ly, lm, ld, 0, 0, 0, 0, tz)) {
			return time.Time{}, false
		}
	}
	// clock time in the place's zone: a series that began in summer time
	// still meets at 8:00 after the clocks change
	f := first.In(tz)
	return time.Date(y, m, d, f.Hour(), f.Minute(), 0, 0, tz), true
}
