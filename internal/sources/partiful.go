package sources

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/lcommit/nearby/internal/event"
	"github.com/lcommit/nearby/internal/place"
)

// partifulRegions are the cities Partiful's explore page covers, by slug.
var partifulRegions = []struct {
	slug     string
	lat, lon float64
}{
	{"sf", 37.7749, -122.4194},
	{"la", 34.0522, -118.2437},
	{"nyc", 40.7128, -74.0060},
}

// partifulSlug is the explore region within 100 km of p, or "".
func partifulSlug(p place.Place) string {
	for _, r := range partifulRegions {
		if place.Km(p.Lat, p.Lon, r.lat, r.lon) <= 100 {
			return r.slug
		}
	}
	return ""
}

// Partiful reads Partiful's explore page for your region: public parties
// and gatherings, many of them free to RSVP to. Read once a sync per region.
func Partiful(c Ctx) ([]*event.Event, error) {
	slug := partifulSlug(c.Place)
	key := "partiful.com/explore/" + slug
	if slug == "" || c.DoneHosts[key] {
		return nil, nil
	}
	if c.DoneHosts != nil {
		c.DoneHosts[key] = true
	}
	page, err := c.C.Page("https://partiful.com/explore/" + slug)
	if err != nil {
		return nil, err
	}
	evs, err := partifulParse(page, c.Place.Location())
	if err != nil {
		return nil, err
	}
	var out []*event.Event
	for _, e := range evs {
		if within(e, c) {
			out = append(out, e)
		}
	}
	return out, nil
}

type partifulEvent struct {
	ID           string `json:"id"`
	Title        string `json:"title"`
	Description  string `json:"description"`
	StartDate    string `json:"startDate"`
	EndDate      string `json:"endDate"`
	Timezone     string `json:"timezone"`
	IsPublic     bool   `json:"isPublic"`
	Status       string `json:"status"`
	Going        int    `json:"goingGuestCount"`
	LocationInfo struct {
		Type     string `json:"type"`
		MapsInfo struct {
			Name         string   `json:"name"`
			AddressLines []string `json:"addressLines"`
			Approximate  string   `json:"approximateLocation"`
			AppleMapsURL string   `json:"appleMapsUrl"`
		} `json:"mapsInfo"`
		Neighborhood string `json:"neighborhood"`
	} `json:"locationInfo"`
}

var (
	pfHostedBy = regexp.MustCompile(`hosted by ([^.\n]+)\.`)
	pfNotOurs  = regexp.MustCompile(`(?s)\n*This event is not hosted by Partiful\..*$`)
	pfPoint    = regexp.MustCompile(`[?&]sll=(-?[\d.]+),(-?[\d.]+)`)
)

// partifulParse finds every event in the page's data, wherever the page
// puts it (trending, sections, the feed), each once.
func partifulParse(page string, tz *time.Location) ([]*event.Event, error) {
	var root any
	if !nextData(page, &root) {
		return nil, fmt.Errorf("partiful: page has no event data")
	}
	seen := map[string]bool{}
	var out []*event.Event
	var walk func(v any)
	walk = func(v any) {
		switch v := v.(type) {
		case map[string]any:
			if _, ok := v["startDate"]; ok && v["title"] != nil {
				b, _ := json.Marshal(v)
				var pe partifulEvent
				if json.Unmarshal(b, &pe) == nil && !seen[pe.ID] {
					seen[pe.ID] = true
					if e := pe.toEvent(tz); e != nil {
						out = append(out, e)
					}
				}
				return
			}
			for _, x := range v {
				walk(x)
			}
		case []any:
			for _, x := range v {
				walk(x)
			}
		}
	}
	walk(root)
	return out, nil
}

func (pe partifulEvent) toEvent(tz *time.Location) *event.Event {
	if pe.ID == "" || !pe.IsPublic || pe.Status != "" && pe.Status != "PUBLISHED" {
		return nil
	}
	if l, err := time.LoadLocation(pe.Timezone); err == nil && pe.Timezone != "" {
		tz = l
	}
	start, err := time.Parse(time.RFC3339, pe.StartDate)
	if err != nil {
		return nil
	}
	m := pe.LocationInfo.MapsInfo
	e := &event.Event{
		ID: "partiful:" + pe.ID, Source: "partiful", Title: strings.TrimSpace(pe.Title),
		URL: "https://partiful.com/e/" + pe.ID, Start: start.In(tz), Going: pe.Going,
		Venue: m.Name, Address: strings.Join(m.AddressLines, ", "), Area: pe.LocationInfo.Neighborhood,
		Online: pe.LocationInfo.Type == "virtual",
	}
	if end, err := time.Parse(time.RFC3339, pe.EndDate); err == nil && end.After(start) {
		e.End = end.In(tz)
	}
	if e.Venue == "" && len(m.AddressLines) > 0 {
		e.Venue = m.AddressLines[0]
	}
	if p := pfPoint.FindStringSubmatch(m.AppleMapsURL); p != nil {
		e.Lat, _ = strconv.ParseFloat(p[1], 64)
		e.Lon, _ = strconv.ParseFloat(p[2], 64)
	}
	for _, h := range pfHostedBy.FindAllStringSubmatch(pe.Description, -1) {
		if h := strings.TrimSpace(h[1]); h != "Partiful" {
			e.Host = h
			e.HostID = "partiful:" + event.Norm(h)
		}
	}
	e.Desc = strings.TrimSpace(pfNotOurs.ReplaceAllString(pe.Description, ""))
	if i := strings.IndexByte(e.Desc, '\n'); i > 0 {
		e.Summary = e.Desc[:i]
	} else {
		e.Summary = e.Desc
	}
	return e
}
