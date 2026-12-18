package sources

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/lcommit/nearby/internal/event"
	"github.com/lcommit/nearby/internal/fetch"
)

// Eventbrite reads Eventbrite's city pages: today, tomorrow, this weekend,
// and a search for each lens's words. A city's today page runs to dozens
// of pages of 20 (hundreds of events in a big city on a Friday), and Eventbrite
// blocks after a few dozen requests close together, so the pages go deep
// only where you are (the first area) and stay shallow for the others,
// about as many requests in all as before.
func Eventbrite(c Ctx) ([]*event.Event, error) {
	base := "https://www.eventbrite.com/d/" + c.Place.Slug() + "/"
	type q struct {
		path  string
		pages int
	}
	// Eventbrite blocks long runs of pages: only your own area, a few
	// pages, no word searches, once a day.
	if !c.Primary {
		return nil, nil
	}
	deep := max(1, min(eventbriteDeep, c.Cap()/20, 3))
	qs := []q{{"events--today/", deep}, {"events--tomorrow/", max(1, deep/2)}, {"events--this-weekend/", 1}}
	seen := map[string]*event.Event{}
	var firstErr error
	ok := 0
	for _, x := range qs {
		for p := 1; p <= x.pages; p++ {
			u := base + x.path
			if p > 1 {
				u += "?page=" + strconv.Itoa(p)
			}
			page, err := c.C.Page(u)
			if err != nil {
				if firstErr == nil {
					firstErr = err
				}
				if fetch.IsBlocked(err) {
					return nil, err // stop asking: more would only make it worse
				}
				break
			}
			evs, more, err := eventbriteParse(page, c.Place.Location())
			if err != nil {
				if firstErr == nil {
					firstErr = err
				}
				if fetch.IsBlocked(err) {
					return nil, err
				}
				break
			}
			ok++
			for _, e := range evs {
				if within(e, c) {
					seen[e.ID] = e
				}
			}
			if !more {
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

// eventbriteDeep is how many pages of today the first area reads.
const eventbriteDeep = 12

func eventbriteParse(page string, tz *time.Location) ([]*event.Event, bool, error) {
	const marker = "window.__SERVER_DATA__ = "
	i := strings.Index(page, marker)
	if i < 0 {
		// what Eventbrite serves when it has had enough of us
		return nil, false, fetch.Blocked{Status: 200, Why: "page has no event data"}
	}
	var sd struct {
		SearchData struct {
			Events struct {
				Results []struct {
					ID          string `json:"id"`
					Name        string `json:"name"`
					Summary     string `json:"summary"`
					StartDate   string `json:"start_date"`
					StartTime   string `json:"start_time"`
					EndDate     string `json:"end_date"`
					EndTime     string `json:"end_time"`
					Timezone    string `json:"timezone"`
					URL         string `json:"url"`
					Online      bool   `json:"is_online_event"`
					Cancelled   *bool  `json:"is_cancelled"`
					OrganizerID string `json:"primary_organizer_id"`
					SeriesID    string `json:"series_id"`
					Tags        []struct {
						DisplayName string `json:"display_name"`
					} `json:"tags"`
					Venue *struct {
						Name    string `json:"name"`
						Address struct {
							Lat     string `json:"latitude"`
							Lon     string `json:"longitude"`
							Display string `json:"localized_address_display"`
						} `json:"address"`
					} `json:"primary_venue"`
				} `json:"results"`
				Pagination struct {
					PageNumber int `json:"page_number"`
					PageCount  int `json:"page_count"`
				} `json:"pagination"`
			} `json:"events"`
		} `json:"search_data"`
	}
	dec := json.NewDecoder(strings.NewReader(page[i+len(marker):]))
	if err := dec.Decode(&sd); err != nil {
		return nil, false, fmt.Errorf("eventbrite: %v", err)
	}
	r := sd.SearchData.Events
	var out []*event.Event
	for _, x := range r.Results {
		if x.Cancelled != nil && *x.Cancelled {
			continue
		}
		loc := tz
		if l, err := time.LoadLocation(x.Timezone); err == nil && x.Timezone != "" {
			loc = l
		}
		start, err := time.ParseInLocation("2006-01-02 15:04", x.StartDate+" "+x.StartTime, loc)
		if err != nil {
			continue
		}
		e := &event.Event{
			ID: "eventbrite:" + x.ID, Source: "eventbrite", Title: strings.TrimSpace(x.Name),
			Summary: strings.TrimSpace(x.Summary), Start: start, URL: x.URL, Online: x.Online,
		}
		if end, err := time.ParseInLocation("2006-01-02 15:04", x.EndDate+" "+x.EndTime, loc); err == nil {
			e.End = end
		}
		if x.OrganizerID != "" {
			e.HostID = "eventbrite:" + x.OrganizerID
		}
		if x.SeriesID != "" {
			e.Series = "part of a series"
		}
		for _, t := range x.Tags {
			if t.DisplayName != "" {
				e.Tags = append(e.Tags, t.DisplayName)
			}
		}
		if v := x.Venue; v != nil {
			e.Venue = v.Name
			e.Address = v.Address.Display
			e.Lat, _ = strconv.ParseFloat(v.Address.Lat, 64)
			e.Lon, _ = strconv.ParseFloat(v.Address.Lon, 64)
		}
		out = append(out, e)
	}
	return out, r.Pagination.PageNumber < r.Pagination.PageCount, nil
}
