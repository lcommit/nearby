package sources

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lcommit/nearby/internal/event"
	"github.com/lcommit/nearby/internal/fetch"
	"github.com/lcommit/nearby/internal/place"
)

// fakeSite answers requests from saved fixtures, never the network, and
// remembers what was asked.
type fakeSite struct {
	mu    sync.Mutex
	asked []string
	serve func(r *http.Request, body string) (int, string)
}

func (f *fakeSite) RoundTrip(r *http.Request) (*http.Response, error) {
	body := ""
	if r.Body != nil {
		b, _ := io.ReadAll(r.Body)
		body = string(b)
	}
	f.mu.Lock()
	f.asked = append(f.asked, r.Method+" "+r.URL.String()+" "+body)
	f.mu.Unlock()
	code, out := f.serve(r, body)
	return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(out)), Header: http.Header{}, Request: r}, nil
}

func (f *fakeSite) count(substr string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, a := range f.asked {
		if strings.Contains(a, substr) {
			n++
		}
	}
	return n
}

func fixture(t *testing.T, name string) string {
	b, err := os.ReadFile("testdata/paging/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// seattle is a neutral example place: Seattle City Hall, a public building.
var seattle = place.Place{City: "Seattle", Region: "Washington", State: "WA", Country: "US", Lat: 47.6036, Lon: -122.3294, TZ: "America/Los_Angeles"}

// fakeCtx is a Ctx at 2 pm on Friday Dec 11 2026 in Seattle, reading
// through f.
func fakeCtx(f *fakeSite, wide bool) Ctx {
	fc := fetch.New()
	fc.Pause, fc.Slow = 0, nil
	fc.HTTP = &http.Client{Transport: f}
	tz := seattle.Location()
	return Ctx{C: fc, Place: seattle, Days: 30, Now: time.Date(2026, 12, 11, 14, 0, 0, 0, tz),
		Wide: wide, Primary: true, Log: func(string, ...any) {}}
}

func titles(evs []*event.Event) map[string]*event.Event {
	m := map[string]*event.Event{}
	for _, e := range evs {
		m[e.Title] = e
	}
	return m
}

func TestNearUntil(t *testing.T) {
	c := fakeCtx(&fakeSite{}, false)
	if got := c.NearUntil().Format("Jan 2 15:04"); got != "Dec 13 00:00" {
		t.Fatal(got)
	}
	if !c.End().Equal(c.NearUntil()) {
		t.Fatal("a near sync should end at NearUntil")
	}
	c.Wide = true
	if !c.End().Equal(c.Until()) {
		t.Fatal("a wide sync should end at Until")
	}
}

func meetupFake(t *testing.T) *fakeSite {
	return &fakeSite{serve: func(r *http.Request, body string) (int, string) {
		if r.URL.Path != "/gql2" {
			return 404, ""
		}
		if r.Header.Get("apollographql-client-name") == "" {
			return 403, "" // what Meetup says without it
		}
		var q struct {
			Op   string         `json:"operationName"`
			Vars map[string]any `json:"variables"`
		}
		json.Unmarshal([]byte(body), &q)
		switch {
		case q.Op == "nearbyEventSearch" || strings.HasPrefix(fmt.Sprint(q.Vars["startDateRange"]), "2026-12-13"):
			return 200, fixture(t, "meetup_far.json")
		case q.Vars["after"] == "NTA=":
			return 200, fixture(t, "meetup_p2.json")
		case q.Vars["after"] == nil:
			return 200, fixture(t, "meetup_p1.json")
		}
		return 500, ""
	}}
}

func TestMeetupPagesToTheEnd(t *testing.T) {
	f := meetupFake(t)
	evs, err := Meetup(fakeCtx(f, false))
	if err != nil {
		t.Fatal(err)
	}
	m := titles(evs)
	// two pages: 2 + 1 kept (one cancelled, one over already)
	if len(evs) != 3 || m["Friday Night Hike"] == nil || m["Ecstatic Dance"] == nil || m["Board Games at the Cafe"] == nil {
		t.Fatalf("%d %v", len(evs), m)
	}
	if n := f.count("/gql2"); n != 2 {
		t.Fatalf("asked %d times, want 2 (today and tomorrow, two pages)", n)
	}
	if f.count(`"after":"NTA="`) != 1 {
		t.Fatal("second page not asked with the first page's endCursor")
	}
	if f.count(`"eventType":"PHYSICAL"`) != 2 {
		t.Fatal("not in person only")
	}
	h := m["Friday Night Hike"]
	if h.Host != "Trail Hikers" || h.Lat == 0 || h.Going != 9 || h.Price != "free" || h.End.IsZero() || len(h.Tags) == 0 {
		t.Fatalf("%+v", h)
	}
	if g := m["Board Games at the Cafe"]; g.Price != "$5" || g.Series != "Every Friday" {
		t.Fatalf("%+v", g)
	}
}

func TestMeetupWideAndCap(t *testing.T) {
	f := meetupFake(t)
	c := fakeCtx(f, true)
	c.Terms = []string{"poetry", "run club"}
	evs, err := Meetup(c)
	if err != nil {
		t.Fatal(err)
	}
	if titles(evs)["Poetry Salon"] == nil || len(evs) != 4 {
		t.Fatalf("%d %v", len(evs), titles(evs))
	}
	// near (2 pages) + after tomorrow (1) + a search per word (2)
	if n := f.count("/gql2"); n != 5 {
		t.Fatalf("asked %d", n)
	}

	// a cap of 2 stops after the first page
	f = meetupFake(t)
	c = fakeCtx(f, false)
	c.PerQuery = 2
	if _, err := Meetup(c); err != nil {
		t.Fatal(err)
	}
	if n := f.count("/gql2"); n != 1 || f.count(`"first":2`) != 1 {
		t.Fatalf("asked %d: %v", n, f.asked)
	}
}

func TestMeetupFallsBackToPages(t *testing.T) {
	page := read(t, "meetup.html")
	f := &fakeSite{serve: func(r *http.Request, body string) (int, string) {
		if r.URL.Path == "/gql2" {
			return 200, fixture(t, "meetup_err.json")
		}
		return 200, page
	}}
	c := fakeCtx(f, false)
	c.Now = time.Date(2026, 11, 20, 6, 0, 0, 0, time.UTC) // the saved page's day
	evs, err := Meetup(c)
	if err != nil || len(evs) == 0 {
		t.Fatalf("%d %v", len(evs), err)
	}
	if n := f.count("/find/"); n != 2 {
		t.Fatalf("find pages asked %d times, want today and tomorrow", n)
	}
}

func TestLumaNearStopsAfterTomorrow(t *testing.T) {
	f := &fakeSite{serve: func(r *http.Request, body string) (int, string) {
		switch r.URL.Query().Get("pagination_cursor") {
		case "":
			return 200, fixture(t, "luma_p1.json")
		case "c2":
			return 200, fixture(t, "luma_p2.json")
		case "c3":
			return 200, fixture(t, "luma_p3.json")
		}
		return 500, ""
	}}
	evs, err := Luma(fakeCtx(f, false))
	if err != nil || len(evs) != 2 {
		t.Fatalf("%d %v", len(evs), err)
	}
	if n := f.count("lu.ma"); n != 2 {
		t.Fatalf("near: asked %d pages, want 2", n)
	}
	f.asked = nil
	evs, err = Luma(fakeCtx(f, true))
	if err != nil || len(evs) != 5 || f.count("lu.ma") != 3 {
		t.Fatalf("wide: %d events from %d pages, %v", len(evs), f.count("lu.ma"), err)
	}
}

func TestAllEventsPagesTodayAndTimes(t *testing.T) {
	f := &fakeSite{serve: func(r *http.Request, body string) (int, string) {
		p := r.URL.Query().Get("page")
		if p == "" {
			p = "1"
		}
		switch r.URL.Path {
		case "/seattle/today":
			if p <= "3" {
				return 200, fixture(t, "allevents_today_"+p+".html")
			}
		case "/seattle/tomorrow":
			if p == "1" {
				return 200, fixture(t, "allevents_tomorrow_1.html")
			}
		}
		return 200, fixture(t, "allevents_empty.html")
	}}
	evs, err := AllEvents(fakeCtx(f, false))
	if err != nil {
		t.Fatal(err)
	}
	m := titles(evs)
	if len(evs) != 4 {
		for _, e := range evs {
			t.Logf("%s %s %v", e.Title, e.Start, e.NoTime)
		}
		t.Fatalf("%d", len(evs))
	}
	// page 3 brought nothing new: no page 4; tomorrow's page 2 was empty
	if f.count("/today") != 3 || f.count("/tomorrow") != 2 || f.count("/seattle/all") != 0 {
		t.Fatalf("%v", f.asked)
	}
	// times from the page's own list, no event pages read
	if b := m["Big Ballers Dinner"]; b.NoTime || b.Start.Format("15:04") != "19:00" || !b.End.IsZero() {
		t.Fatalf("%+v", b)
	}
	if n := m["Nursery Workday"]; n.NoTime || n.Start.Format("15:04") != "21:00" || n.End.Format("15:04") != "23:30" {
		t.Fatalf("%+v", n)
	}
	if strings.Contains(strings.Join(f.asked, "\n"), "/big-ballers/") {
		t.Fatal("read an event page for a time the listing had")
	}
}

func TestEventbritePagesDeepWhereYouAre(t *testing.T) {
	f := &fakeSite{serve: func(r *http.Request, body string) (int, string) {
		if strings.HasSuffix(r.URL.Path, "/events--today/") {
			p := r.URL.Query().Get("page")
			if p == "" {
				p = "1"
			}
			return 200, fixture(t, "eventbrite_today_"+p+".html")
		}
		return 200, fixture(t, "eventbrite_none.html")
	}}
	evs, err := Eventbrite(fakeCtx(f, true))
	if err != nil {
		t.Fatal(err)
	}
	if f.count("events--today") != 3 || len(evs) != 8 {
		t.Fatalf("%d events, %v", len(evs), f.asked)
	}
}

func doStuffDay(day string, page, n int, next bool) string {
	var sb strings.Builder
	for i := 0; i < n; i++ {
		fmt.Fprintf(&sb, `<div class="ds-listing event-card ds-event-category-music" data-permalink="/events/%s/show-%d-%d">
<span class="ds-listing-event-title-text" itemprop="name">Show %d-%d</span>
<meta itemprop="startDate" datetime="%sT21:00-0800"></div>`, day, page, i, page, i, strings.ReplaceAll(day, "/", "-"))
	}
	if next {
		fmt.Fprintf(&sb, `<a href="?page=%d">next</a>`, page+1)
	}
	return sb.String()
}

func TestDoStuffPagesTodayToTheEnd(t *testing.T) {
	f := &fakeSite{serve: func(r *http.Request, body string) (int, string) {
		day := strings.TrimPrefix(r.URL.Path, "/events/")
		p := 1
		fmt.Sscan(r.URL.Query().Get("page"), &p)
		if p < 6 {
			return 200, doStuffDay(day, p, 25, true)
		}
		return 200, doStuffDay(day, p, 17, false)
	}}
	c := fakeCtx(f, false)
	evs, err := Local(c)
	if err != nil {
		t.Fatal(err)
	}
	// today and tomorrow, six pages each, 142 events a day; nothing later
	if len(evs) != 2*142 || f.count("do206.com/events/2026/12/11") != 6 || f.count("2026/12/13") != 0 {
		t.Fatalf("%d events, %d asked", len(evs), len(f.asked))
	}
	f.asked = nil
	c = fakeCtx(f, true)
	if _, err := Local(c); err != nil {
		t.Fatal(err)
	}
	if f.count("2026/12/13") != 3 || f.count("2027/01/10") != 3 {
		t.Fatalf("wide: later days should read three pages: %d", len(f.asked))
	}
}

func funcheapDay(day string, ids []int) string {
	var sb strings.Builder
	for _, id := range ids {
		fmt.Fprintf(&sb, `<div id="post-%d" class="post category-music region-south-bay">
<span data-event-date="%s 19:00" data-event-date-end=""></span>
<span class="title entry-title"><a href="https://sf.funcheap.com/e%d/">Thing %d</a></span></div>`, id, strings.ReplaceAll(day, "/", "-"), id, id)
	}
	// the site links a next page even past the end
	return sb.String() + fmt.Sprintf(`<a href="https://sf.funcheap.com/%s/page/2/">2</a><a href="https://sf.funcheap.com/%s/page/3/">3</a><a href="https://sf.funcheap.com/%s/page/4/">4</a>`, day, day, day)
}

func TestFuncheapStopsAtAnEmptyPage(t *testing.T) {
	f := &fakeSite{serve: func(r *http.Request, body string) (int, string) {
		parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		day := strings.Join(parts[:3], "/")
		switch {
		case len(parts) == 3:
			return 200, funcheapDay(day, []int{1, 2, 3})
		case parts[4] == "2":
			return 200, funcheapDay(day, []int{4})
		}
		return 200, funcheapDay(day, nil)
	}}
	c := fakeCtx(f, false)
	c.Place.Lat, c.Place.Lon = 37.7749, -122.4194
	evs, err := Funcheap(c)
	if err != nil {
		t.Fatal(err)
	}
	if len(evs) != 4 || f.count("2026/12/11") != 3 || f.count("2026/12/13") != 0 {
		t.Fatalf("%d events: %v", len(evs), f.asked)
	}
}

func TestMeetupWordsOnlyWhereYouAre(t *testing.T) {
	f := meetupFake(t)
	c := fakeCtx(f, true)
	c.Primary = false
	c.Terms = []string{"poetry"}
	if _, err := Meetup(c); err != nil {
		t.Fatal(err)
	}
	if f.count("nearbyEventSearch") != 0 {
		t.Fatal("word searches asked for another area")
	}
}
