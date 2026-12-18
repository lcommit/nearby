package sources

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/lcommit/nearby/internal/event"
	"github.com/lcommit/nearby/internal/fetch"
)

// meetupGQL is the GraphQL endpoint Meetup's own find page calls as you
// scroll (a var so tests can point it at a fixture server).
var meetupGQL = "https://www.meetup.com/gql2"

// meetupRadiusMi is how far around each area to ask about, in miles (the
// API's unit): the areas overlap, and the sync drops what's beyond the
// config's radius.
const meetupRadiusMi = 25.0

// meetupWordsRadiusMi is the radius of the word searches, which are asked
// only around the first area.
const meetupWordsRadiusMi = 50.0

// meetupPage is how many events one API call asks for.
const meetupPage = 50

// Meetup asks Meetup's event search around each area, the way its find
// page does as you scroll: every in-person event today and tomorrow, paged
// to the end, every sync; on a wide sync also the rest of the window and
// (around the first area only, 50 miles) a search for each lens's words. When the API won't answer it falls back to
// the find pages' first screenful.
func Meetup(c Ctx) ([]*event.Event, error) {
	if c.Place.Lat == 0 && c.Place.Lon == 0 {
		return meetupPages(c)
	}
	seen := map[string]*event.Event{}
	add := func(evs []*event.Event) {
		for _, e := range evs {
			if within(e, c) {
				seen[e.ID] = e
			}
		}
	}
	now, near, until := c.Now, c.NearUntil(), c.Until()
	if _, err := meetupPaged(c, meetupRecommended(c, now, near), add); err != nil {
		if fetch.IsBlocked(err) || !schemaChanged(err) {
			return nil, err // a refusal or an outage: the sync backs off
		}
		c.Log("meetup in %s: the API's answer changed shape (%v); reading the find pages instead", c.Place, err)
		return meetupPages(c)
	}
	if c.Wide {
		if near.Before(until) {
			if _, err := meetupPaged(c, meetupRecommended(c, near, until), add); err != nil {
				c.Log("meetup in %s, after tomorrow: %v", c.Place, err)
			}
		}
		// the words once, from where you are, wide enough for every area:
		// asking them around each area took most of a 15-minute sync
		for _, t := range c.Terms {
			if !c.Primary {
				break
			}
			if _, err := meetupPaged(c, meetupSearch(c, t, now, until), add); err != nil {
				c.Log("meetup in %s, %q: %v", c.Place, t, err)
				if fetch.IsBlocked(err) {
					break
				}
			}
		}
	}
	var out []*event.Event
	for _, e := range seen {
		out = append(out, e)
	}
	return out, nil
}

// meetupQuery is one GraphQL search, paged with first/after.
type meetupQuery struct {
	Op    string
	Query string
	Vars  map[string]any
}

const meetupEventFields = `pageInfo { hasNextPage endCursor } totalCount edges { node { id title dateTime endTime description eventType eventUrl status feeSettings { currency amount } group { id name urlname stats { eventRatings { average totalRatings } } } rsvps { totalCount } series { description } venue { name address city state lat lon } } }`

const meetupRecommendedQuery = `query nearbyRecommendedEvents($lat: Float!, $lon: Float!, $startDateRange: String, $endDateRange: String, $first: Int, $after: String, $eventType: EventType, $radius: Float, $sortField: RecommendedEventsSortField, $doConsolidateEvents: Boolean) {
  result: recommendedEvents(filter: {lat: $lat, lon: $lon, startDateRange: $startDateRange, endDateRange: $endDateRange, eventType: $eventType, radius: $radius, doConsolidateEvents: $doConsolidateEvents}, first: $first, after: $after, sort: {sortField: $sortField}) { ` + meetupEventFields + ` }
}`

const meetupSearchQuery = `query nearbyEventSearch($query: String!, $lat: Float!, $lon: Float!, $startDateRange: DateTime, $endDateRange: DateTime, $first: Int, $after: String, $eventType: EventType, $radius: Float, $doConsolidateEvents: Boolean) {
  result: eventSearch(filter: {query: $query, lat: $lat, lon: $lon, startDateRange: $startDateRange, endDateRange: $endDateRange, eventType: $eventType, radius: $radius, doConsolidateEvents: $doConsolidateEvents}, first: $first, after: $after) { ` + meetupEventFields + ` }
}`

func meetupVars(c Ctx, from, to time.Time) map[string]any {
	tz := c.Place.Location()
	return map[string]any{
		"lat": c.Place.Lat, "lon": c.Place.Lon, "radius": meetupRadiusMi,
		"startDateRange": from.In(tz).Format(time.RFC3339), "endDateRange": to.In(tz).Format(time.RFC3339),
		"eventType": "PHYSICAL", "doConsolidateEvents": true,
	}
}

// meetupRecommended is everything in person between from and to, soonest
// first (what the find page lists for a date range).
func meetupRecommended(c Ctx, from, to time.Time) meetupQuery {
	v := meetupVars(c, from, to)
	v["sortField"] = "DATETIME"
	return meetupQuery{"nearbyRecommendedEvents", meetupRecommendedQuery, v}
}

// meetupSearch is a keyword search between from and to.
func meetupSearch(c Ctx, words string, from, to time.Time) meetupQuery {
	v := meetupVars(c, from, to)
	v["query"] = words
	v["radius"] = meetupWordsRadiusMi
	return meetupQuery{"nearbyEventSearch", meetupSearchQuery, v}
}

type meetupResult struct {
	Data struct {
		Result *struct {
			PageInfo struct {
				HasNextPage bool   `json:"hasNextPage"`
				EndCursor   string `json:"endCursor"`
			} `json:"pageInfo"`
			TotalCount int `json:"totalCount"`
			Edges      []struct {
				Node meetupEvent `json:"node"`
			} `json:"edges"`
		} `json:"result"`
	} `json:"data"`
	Errors []struct {
		Message string `json:"message"`
	} `json:"errors"`
}

// meetupPaged asks q page after page until Meetup says there's no more or
// the per-query cap is reached, handing each page's events to add. It
// returns how many listings it read.
func meetupPaged(c Ctx, q meetupQuery, add func([]*event.Event)) (int, error) {
	tz := c.Place.Location()
	limit := c.Cap()
	hdr := map[string]string{
		"apollographql-client-name": "nextjs",
		"Origin":                    "https://www.meetup.com",
		"Referer":                   "https://www.meetup.com/find/?source=EVENTS",
	}
	n, after := 0, ""
	for page := 0; n < limit && page <= limit/meetupPage+1; page++ {
		vars := map[string]any{}
		for k, v := range q.Vars {
			vars[k] = v
		}
		vars["first"] = min(meetupPage, limit-n)
		if after != "" {
			vars["after"] = after
		}
		var r meetupResult
		body := map[string]any{"operationName": q.Op, "query": q.Query, "variables": vars}
		if err := c.C.PostJSON(meetupGQL, body, hdr, &r); err != nil {
			return n, err
		}
		if len(r.Errors) > 0 {
			m := r.Errors[0].Message
			if l := strings.ToLower(m); strings.Contains(l, "rate") || strings.Contains(l, "too many") || strings.Contains(l, "forbidden") {
				return n, fetch.Blocked{Why: "meetup: " + m}
			}
			return n, fmt.Errorf("%w: %s", errMeetupShape, m)
		}
		res := r.Data.Result
		if res == nil {
			return n, fmt.Errorf("%w: no result", errMeetupShape)
		}
		var evs []*event.Event
		for _, ed := range res.Edges {
			if e := ed.Node.toEvent(nil, tz); e != nil {
				evs = append(evs, e)
			}
		}
		add(evs)
		n += len(res.Edges)
		next := res.PageInfo.EndCursor
		if !res.PageInfo.HasNextPage || next == "" || next == after || len(res.Edges) == 0 {
			break
		}
		after = next
	}
	return n, nil
}

// meetupPages is the old way, kept for when the API won't answer: the
// find pages' server-rendered first screenful for each date range and word.
func meetupPages(c Ctx) ([]*event.Event, error) {
	loc := "us--" + strings.ToLower(c.Place.State) + "--" + c.Place.City
	type query struct{ keywords, dateRange string }
	qs := []query{{"", "today"}, {"", "tomorrow"}}
	if c.Wide {
		qs = append(qs, query{"", "this-week"}, query{"", "this-weekend"})
		for _, t := range c.Terms {
			qs = append(qs, query{t, ""})
		}
	}
	seen := map[string]*event.Event{}
	var firstErr error
	ok := 0
	for _, q := range qs {
		v := url.Values{}
		v.Set("location", loc)
		v.Set("source", "EVENTS")
		v.Set("eventType", "inPerson")
		if q.keywords != "" {
			v.Set("keywords", q.keywords)
		}
		if q.dateRange != "" {
			v.Set("dateRange", q.dateRange)
		}
		page, err := c.C.Page("https://www.meetup.com/find/?" + v.Encode())
		if err != nil {
			if fetch.IsBlocked(err) {
				return nil, err // the site said no: stop; the sync rests it
			}
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		evs, err := meetupParse(page, c.Place.Location())
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		ok++
		for _, e := range evs {
			if within(e, c) {
				seen[e.ID] = e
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

type meetupGroup struct {
	Ref     string `json:"__ref"`
	ID      string
	Name    string
	Urlname string
	Stats   *struct {
		EventRatings struct {
			Average      float64
			TotalRatings int
		}
	}
}

// meetupEvent is an event as the API gives it, or as the find page's
// Apollo state keeps it (where the group is a reference).
type meetupEvent struct {
	ID          string
	Title       string
	Description string
	DateTime    string
	EndTime     string
	EventType   string
	EventURL    string `json:"eventUrl"`
	Status      string
	Group       meetupGroup
	Rsvps       *struct {
		TotalCount int
	}
	Series *struct {
		Description string
	}
	Venue *struct {
		Name, Address, City, State string
		Lat, Lon, Lng              float64
	}
	FeeSettings *struct {
		Amount   float64
		Currency string
	}
}

func (x meetupEvent) toEvent(groups map[string]meetupGroup, tz *time.Location) *event.Event {
	if x.Title == "" || x.DateTime == "" || x.Status == "CANCELLED" {
		return nil
	}
	start, err := time.Parse(time.RFC3339, x.DateTime)
	if err != nil {
		return nil
	}
	e := &event.Event{
		ID: "meetup:" + x.ID, Source: "meetup", Title: strings.TrimSpace(x.Title),
		Desc: strings.TrimSpace(x.Description), Start: start.In(tz), URL: x.EventURL,
		Online: x.EventType == "ONLINE",
	}
	if t, err := time.Parse(time.RFC3339, x.EndTime); err == nil {
		e.End = t.In(tz)
	}
	g, ok := groups[x.Group.Ref]
	if !ok && x.Group.Name != "" {
		g, ok = x.Group, true
	}
	if ok {
		e.Host = g.Name
		e.HostID = "meetup:" + g.Urlname
		if g.Stats != nil && g.Stats.EventRatings.TotalRatings > 0 {
			e.Tags = append(e.Tags, fmt.Sprintf("rated %.1f by %d", g.Stats.EventRatings.Average, g.Stats.EventRatings.TotalRatings))
		}
	} else if x.Group.Urlname != "" {
		e.HostID = "meetup:" + x.Group.Urlname
	}
	if x.Rsvps != nil {
		e.Going = x.Rsvps.TotalCount
	}
	if x.Series != nil {
		e.Series = x.Series.Description
	}
	if v := x.Venue; v != nil {
		e.Venue = v.Name
		if v.Address != "" && v.Address != v.Name {
			e.Address = v.Address + ", " + v.City
		} else if v.City != "" {
			e.Address = v.Address + ", " + v.City
		}
		lon := v.Lon
		if lon == 0 {
			lon = v.Lng
		}
		if v.Lat != 0 && lon != 0 {
			e.Lat, e.Lon = v.Lat, lon
		}
	}
	if f := x.FeeSettings; f != nil && f.Amount > 0 {
		e.Price = fmt.Sprintf("$%.0f", f.Amount)
	} else {
		e.Price = "free"
	}
	return e
}

func meetupParse(page string, tz *time.Location) ([]*event.Event, error) {
	var nd struct {
		Props struct {
			PageProps struct {
				Apollo map[string]json.RawMessage `json:"__APOLLO_STATE__"`
			} `json:"pageProps"`
		} `json:"props"`
	}
	if !nextData(page, &nd) || nd.Props.PageProps.Apollo == nil {
		return nil, fmt.Errorf("meetup: page has no event data")
	}
	ap := nd.Props.PageProps.Apollo
	groups := map[string]meetupGroup{}
	for k, raw := range ap {
		if strings.HasPrefix(k, "Group:") {
			var g meetupGroup
			json.Unmarshal(raw, &g)
			groups[k] = g
		}
	}
	var out []*event.Event
	for k, raw := range ap {
		if !strings.HasPrefix(k, "Event:") {
			continue
		}
		var x meetupEvent
		if json.Unmarshal(raw, &x) != nil {
			continue
		}
		if e := x.toEvent(groups, tz); e != nil {
			out = append(out, e)
		}
	}
	return out, nil
}

// schemaChanged: the GraphQL answer came back but not in the shape we
// read (Meetup changed it): the one failure worth reading pages for.
func schemaChanged(err error) bool {
	var se *json.SyntaxError
	var te *json.UnmarshalTypeError
	return errors.As(err, &se) || errors.As(err, &te) || errors.Is(err, errMeetupShape)
}

var errMeetupShape = errors.New("meetup: unexpected answer")
