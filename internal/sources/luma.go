package sources

import (
	"fmt"
	"github.com/lcommit/nearby/internal/fetch"
	"net/url"
	"strings"
	"time"

	"github.com/lcommit/nearby/internal/event"
)

type lumaPage struct {
	Entries []struct {
		Event struct {
			APIID        string    `json:"api_id"`
			Name         string    `json:"name"`
			StartAt      time.Time `json:"start_at"`
			EndAt        time.Time `json:"end_at"`
			URL          string    `json:"url"`
			LocationType string    `json:"location_type"`
			RecurrenceID *string   `json:"recurrence_id"`
			Geo          struct {
				Address     string `json:"address"`
				Sublocality string `json:"sublocality"`
				CityState   string `json:"city_state"`
				Full        string `json:"full_address"`
			} `json:"geo_address_info"`
			Coordinate *struct {
				Latitude  float64 `json:"latitude"`
				Longitude float64 `json:"longitude"`
			} `json:"coordinate"`
		} `json:"event"`
		Calendar struct {
			APIID      string `json:"api_id"`
			Name       string `json:"name"`
			IsPersonal bool   `json:"is_personal"`
			Desc       string `json:"description_short"`
		} `json:"calendar"`
		Hosts []struct {
			Name string `json:"name"`
		} `json:"hosts"`
		GuestCount int `json:"guest_count"`
		TicketInfo *struct {
			IsFree bool `json:"is_free"`
			Price  *struct {
				Cents    int    `json:"cents"`
				Currency string `json:"currency"`
			} `json:"price"`
		} `json:"ticket_info"`
	} `json:"entries"`
	HasMore    bool   `json:"has_more"`
	NextCursor string `json:"next_cursor"`
}

// Luma reads Luma's discover feed around you: everything public nearby,
// soonest first, paged until it's past the end of what this sync reads
// (today and tomorrow, or on a wide sync the whole window: past the old
// ten pages, which ran out about ten days ahead in a busy city).
func Luma(c Ctx) ([]*event.Event, error) {
	var out []*event.Event
	tz := c.Place.Location() // Luma gives UTC; days are reckoned locally
	cursor := ""
	pages := max(1, c.Cap()/50)
	if c.Wide {
		pages *= 2
	}
	for page := 0; page < pages; page++ {
		q := url.Values{}
		q.Set("pagination_limit", "50")
		q.Set("latitude", fmt.Sprint(c.Place.Lat))
		q.Set("longitude", fmt.Sprint(c.Place.Lon))
		if cursor != "" {
			q.Set("pagination_cursor", cursor)
		}
		var p lumaPage
		if err := c.C.JSON("https://api.lu.ma/discover/get-paginated-events?"+q.Encode(), &p); err != nil {
			if len(out) > 0 && !fetch.IsBlocked(err) {
				c.Log("luma: page %d: %v", page+1, err)
				break
			}
			return nil, err
		}
		late := 0
		for _, x := range p.Entries {
			ev := x.Event
			e := &event.Event{
				ID: "luma:" + ev.APIID, Source: "luma", Title: strings.TrimSpace(ev.Name),
				Start: ev.StartAt.In(tz), End: ev.EndAt.In(tz), URL: "https://luma.com/" + ev.URL,
				Online: ev.LocationType != "offline", Going: x.GuestCount,
				Area: ev.Geo.Sublocality, Address: ev.Geo.Full,
			}
			if ev.Geo.Address != "" {
				e.Venue = ev.Geo.Address
			}
			if ev.Coordinate != nil {
				e.Lat, e.Lon = ev.Coordinate.Latitude, ev.Coordinate.Longitude
			}
			if !x.Calendar.IsPersonal && x.Calendar.Name != "" {
				e.Host = x.Calendar.Name
				e.HostID = "luma:" + x.Calendar.APIID
				e.Summary = x.Calendar.Desc
			} else {
				var names []string
				for _, h := range x.Hosts {
					names = append(names, h.Name)
				}
				e.Host = strings.Join(names, ", ")
				e.HostID = "luma:" + x.Calendar.APIID
			}
			if t := x.TicketInfo; t != nil {
				if t.IsFree {
					e.Price = "free"
				} else if t.Price != nil && t.Price.Cents > 0 {
					e.Price = fmt.Sprintf("$%d", t.Price.Cents/100)
				}
			}
			if ev.RecurrenceID != nil && *ev.RecurrenceID != "" {
				e.Series = "repeats"
			}
			if !e.Start.Before(c.End()) {
				late++
			}
			if within(e, c) {
				out = append(out, e)
			}
		}
		if !p.HasMore || p.NextCursor == "" || late > len(p.Entries)/2 {
			break
		}
		cursor = p.NextCursor
	}
	return out, nil
}
