// Package place is where you are: set in the config (`nearby init`).
// Only `nearby where` asks ipinfo.io for a guess, and only when you run it.
package place

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Place is a city and a point in it.
type Place struct {
	City     string    `json:"city"`
	Region   string    `json:"region"` // "Texas"
	State    string    `json:"state"`  // "TX" (US only)
	Country  string    `json:"country"`
	Lat      float64   `json:"lat"`
	Lon      float64   `json:"lon"`
	TZ       string    `json:"tz"`
	From     string    `json:"from"` // "config" or "ip"
	LookedUp time.Time `json:"looked_up"`
}

func (p Place) String() string {
	if p.State != "" {
		return p.City + ", " + p.State
	}
	return p.City
}

// Slug is the city as Eventbrite and Meetup spell it in URLs: tx--austin.
func (p Place) Slug() string {
	return strings.ToLower(p.State) + "--" + strings.ReplaceAll(strings.ToLower(p.City), " ", "-")
}

// DistanceText is km as you'd say it here: miles in the US ("2.1 mi",
// "14 mi"), else kilometres.
func (p Place) DistanceText(km float64) string {
	unit, n := "km", km
	if p.Country == "US" || p.Country == "" {
		unit, n = "mi", km*0.621371
	}
	if n < 10 {
		return fmt.Sprintf("%.1f %s", n, unit)
	}
	return fmt.Sprintf("%.0f %s", n, unit)
}

// Areas are where to look: here first, then each configured area not the
// same city, with its state and time zone filled in from here when unset.
func Areas(here Place, areas []Place) []Place {
	out := []Place{here}
	for _, a := range areas {
		if a.City == "" {
			continue
		}
		if a.State == "" {
			a.State = StateAbbr(a.Region)
		}
		if a.State == "" {
			a.State = here.State
		}
		if a.Country == "" {
			a.Country = here.Country
		}
		if a.TZ == "" {
			a.TZ = here.TZ
		}
		a.From = "config"
		dup := false
		for _, o := range out {
			dup = dup || strings.EqualFold(o.City, a.City) && o.State == a.State
		}
		if !dup {
			out = append(out, a)
		}
	}
	return out
}

// Location is the time zone, or Local.
func (p Place) Location() *time.Location {
	if p.TZ != "" {
		if l, err := time.LoadLocation(p.TZ); err == nil {
			return l
		}
	}
	return time.Local
}

// ErrNoPlace is a config without a place.
var ErrNoPlace = errors.New("no place set: run `nearby init`, or set [place] in the config")

// Resolve is the configured place, its state worked out from its region.
// nearby never guesses where you are on its own.
func Resolve(cfg *Place) (Place, error) {
	if cfg == nil || cfg.City == "" || cfg.Lat == 0 && cfg.Lon == 0 {
		return Place{}, ErrNoPlace
	}
	p := *cfg
	p.From = "config"
	if p.State == "" {
		p.State = StateAbbr(p.Region)
	}
	if p.Country == "" && p.State != "" {
		p.Country = "US"
	}
	return p, nil
}

// LookupURL is where Guess asks (tests point it elsewhere).
var LookupURL = "https://ipinfo.io/json"

// Guess asks ipinfo.io where this internet address is: only when you run
// `nearby where`, never on its own. It sends nothing but the request.
func Guess() (Place, error) {
	c := http.Client{Timeout: 8 * time.Second}
	req, _ := http.NewRequest("GET", LookupURL, nil)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "nearby (+https://github.com/lcommit/nearby)")
	resp, err := c.Do(req)
	if err != nil {
		return Place{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return Place{}, fmt.Errorf("ipinfo: %s", resp.Status)
	}
	var r struct {
		City, Region, Country, Loc, Timezone string
	}
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil {
		return Place{}, err
	}
	lat, lon, ok := strings.Cut(r.Loc, ",")
	if r.City == "" || !ok {
		return Place{}, errors.New("ipinfo gave no city")
	}
	p := Place{City: r.City, Region: r.Region, Country: r.Country, TZ: r.Timezone, From: "ip", LookedUp: time.Now()}
	p.Lat, _ = strconv.ParseFloat(lat, 64)
	p.Lon, _ = strconv.ParseFloat(lon, 64)
	if r.Country == "US" {
		p.State = StateAbbr(r.Region)
	}
	return p, nil
}

// Km is the distance between two points.
func Km(lat1, lon1, lat2, lon2 float64) float64 {
	const r = 6371.0
	rad := math.Pi / 180
	dl := (lat2 - lat1) * rad
	dn := (lon2 - lon1) * rad
	a := math.Sin(dl/2)*math.Sin(dl/2) + math.Cos(lat1*rad)*math.Cos(lat2*rad)*math.Sin(dn/2)*math.Sin(dn/2)
	return 2 * r * math.Asin(math.Sqrt(a))
}

var states = map[string]string{
	"alabama": "AL", "alaska": "AK", "arizona": "AZ", "arkansas": "AR", "california": "CA", "colorado": "CO",
	"connecticut": "CT", "delaware": "DE", "district of columbia": "DC", "florida": "FL", "georgia": "GA",
	"hawaii": "HI", "idaho": "ID", "illinois": "IL", "indiana": "IN", "iowa": "IA", "kansas": "KS",
	"kentucky": "KY", "louisiana": "LA", "maine": "ME", "maryland": "MD", "massachusetts": "MA",
	"michigan": "MI", "minnesota": "MN", "mississippi": "MS", "missouri": "MO", "montana": "MT",
	"nebraska": "NE", "nevada": "NV", "new hampshire": "NH", "new jersey": "NJ", "new mexico": "NM",
	"new york": "NY", "north carolina": "NC", "north dakota": "ND", "ohio": "OH", "oklahoma": "OK",
	"oregon": "OR", "pennsylvania": "PA", "rhode island": "RI", "south carolina": "SC", "south dakota": "SD",
	"tennessee": "TN", "texas": "TX", "utah": "UT", "vermont": "VT", "virginia": "VA", "washington": "WA",
	"west virginia": "WV", "wisconsin": "WI", "wyoming": "WY",
}

// StateAbbr turns "Texas" into "TX" (and leaves "TX" alone).
func StateAbbr(region string) string {
	if len(region) == 2 {
		return strings.ToUpper(region)
	}
	return states[strings.ToLower(strings.TrimSpace(region))]
}
