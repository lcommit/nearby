package publish

import (
	"bytes"
	"embed"
	"encoding/csv"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"html/template"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	ttemplate "text/template"
)

//go:embed site/index.html
var indexHTML string

//go:embed site/about.html
var aboutHTML string

//go:embed site/README.md.tmpl
var readmeTmpl string

// static files copied as they are (fonts: SIL Open Font License)
//
//go:embed site/favicon.svg site/fonts
var static embed.FS

var sourceNames = map[string]string{
	"allevents": "AllEvents", "dothebay": "Do The Bay", "eventbrite": "Eventbrite", "funcheap": "Funcheap",
	"luma": "Luma", "meetup": "Meetup", "partiful": "Partiful",
}

// SourceName is how a source is written for people ("Do The Bay").
func SourceName(src string) string {
	if n, ok := sourceNames[src]; ok {
		return n
	}
	return src
}

// FeedLen is how many newly found events the Atom feed carries.
const FeedLen = 300

// Meta is data.json's header: when and what.
type Meta struct {
	Title     string    `json:"title"`
	Region    string    `json:"region"`
	Generated time.Time `json:"generated"`
	SyncedAt  time.Time `json:"synced_at"`
	Count     int       `json:"count"`
	Sources   []string  `json:"sources"`
	Contact   string    `json:"contact,omitempty"`
	RepoURL   string    `json:"repo_url,omitempty"`
	From      string    `json:"from,omitempty"`
}

// Doc is events.json.
type Doc struct {
	Meta   Meta  `json:"meta"`
	Events []Row `json:"events"`
}

// Write puts the whole site in dir: index.html, events.json, events.csv,
// events.ics, feed.xml, README.md. Files are written beside and renamed in,
// so a reader never sees half of one.
func Write(dir string, rows []Row, syncedAt, now time.Time, o Options) error {
	if o.RepoURL == "" {
		o.RepoURL = RepoURL
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	srcs := map[string]bool{}
	for _, r := range rows {
		srcs[r.Source] = true
	}
	meta := Meta{Title: o.Title, Region: o.Region, Generated: now, SyncedAt: syncedAt, Count: len(rows),
		Contact: o.Contact, RepoURL: o.RepoURL, From: o.From}
	for s := range srcs {
		meta.Sources = append(meta.Sources, s)
	}
	sort.Strings(meta.Sources)
	if rows == nil {
		rows = []Row{}
	}

	js, err := json.Marshal(Doc{Meta: meta, Events: rows})
	if err != nil {
		return err
	}
	files := map[string][]byte{
		"events.json": js,
		"events.csv":  CSV(rows),
		"events.ics":  ICS(rows, o, now),
		"feed.xml":    Atom(rows, o, now),
	}
	var b bytes.Buffer
	var names []string
	for _, src := range meta.Sources {
		names = append(names, SourceName(src))
	}
	nj, _ := json.Marshal(sourceNames)
	if err := template.Must(template.New("i").Delims("[[", "]]").Parse(indexHTML)).Execute(&b,
		map[string]any{"O": o, "M": meta, "Names": names, "NamesJSON": string(nj)}); err != nil {
		return err
	}
	files["index.html"] = b.Bytes()
	b = bytes.Buffer{}
	if err := template.Must(template.New("a").Delims("[[", "]]").Parse(aboutHTML)).Execute(&b,
		map[string]any{"O": o, "M": meta, "Names": names}); err != nil {
		return err
	}
	files["about.html"] = b.Bytes()
	b = bytes.Buffer{}
	if err := templateText(readmeTmpl, &b, map[string]any{"O": o, "M": meta, "Fields": Fields, "FeedLen": FeedLen, "Names": names}); err != nil {
		return err
	}
	files["README.md"] = b.Bytes()

	err = fs.WalkDir(static, "site", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := static.ReadFile(p)
		files[strings.TrimPrefix(p, "site/")] = b
		return err
	})
	if err != nil {
		return err
	}
	paths := make([]string, 0, len(files))
	for n := range files {
		paths = append(paths, n)
	}
	sort.Strings(paths)
	for _, n := range paths {
		if err := os.MkdirAll(filepath.Join(dir, filepath.Dir(n)), 0o755); err != nil {
			return err
		}
		tmp := filepath.Join(dir, filepath.Dir(n), "."+filepath.Base(n)+".tmp")
		if err := os.WriteFile(tmp, files[n], 0o644); err != nil {
			return err
		}
		if err := os.Rename(tmp, filepath.Join(dir, n)); err != nil {
			return err
		}
	}
	return nil
}

// Fields are the CSV's columns, with what each means (the README lists them).
var Fields = [][2]string{
	{"id", "nearby's id for the event (source:its id); stays the same from day to day"},
	{"title", "the event's name"},
	{"start", "when it starts (RFC 3339, with the local offset)"},
	{"end", "when it ends, if the listing says"},
	{"date_only", "true when the listing gave a day but no time"},
	{"city", "the town: from the address, else from events next door, else the area the listing names (\"Downtown\")"},
	{"venue", "the place's name"},
	{"address", "the street address, as listed"},
	{"lat", "latitude (empty when nearby only guessed the spot)"},
	{"lon", "longitude"},
	{"online", "true for an online event"},
	{"host", "the group, calendar or organizer"},
	{"price", `"free", a price like "$15", or empty when unknown`},
	{"category", "the source's own category, when it has one"},
	{"tags", "the source's tags, separated by \"; \""},
	{"series", `what the listing says about repeats ("Every week on Wednesday", "Through Jan 03")`},
	{"rsvps", "how many people the listing said were going"},
	{"excerpt", "the start of the description (the whole one is on the event's page)"},
	{"source", "the site it was found on (meetup, luma, eventbrite, …)"},
	{"url", "the event's page: go here to sign up"},
	{"also_urls", "the same event on other sites, separated by spaces"},
	{"promo_score", "nearby's guess at how promotional it is: 3 and up is mostly an ad or an always-on attraction"},
	{"promo_reasons", "why, separated by \"; \""},
	{"first_seen", "when nearby first found it"},
}

// CSV is events.csv: one row per event, columns as in Fields.
func CSV(rows []Row) []byte {
	var b bytes.Buffer
	b.WriteString("\uFEFF") // so Excel reads it as UTF-8
	w := csv.NewWriter(&b)
	head := make([]string, len(Fields))
	for i, f := range Fields {
		head[i] = f[0]
	}
	w.Write(head)
	t := func(x time.Time) string {
		if x.IsZero() {
			return ""
		}
		return x.Format(time.RFC3339)
	}
	f := func(x float64) string {
		if x == 0 {
			return ""
		}
		return strconv.FormatFloat(x, 'f', 6, 64)
	}
	bo := func(x bool) string {
		if x {
			return "true"
		}
		return ""
	}
	in := func(x int) string {
		if x == 0 {
			return ""
		}
		return strconv.Itoa(x)
	}
	for _, r := range rows {
		w.Write([]string{r.ID, r.Title, t(r.Start), t(r.End), bo(r.DateOnly), r.City, r.Venue, r.Address,
			f(r.Lat), f(r.Lon), bo(r.Online), r.Host, r.Price, r.Category, strings.Join(r.Tags, "; "),
			r.Series, in(r.RSVPs), r.Excerpt, r.Source, r.URL, strings.Join(r.AlsoURLs, " "),
			strconv.Itoa(r.Promo), strings.Join(r.PromoWhy, "; "), t(r.FirstSeen)})
	}
	w.Flush()
	return b.Bytes()
}

// ICS is events.ics, an iCalendar file of every event, for a calendar to
// import or subscribe to.
func ICS(rows []Row, o Options, now time.Time) []byte {
	var b bytes.Buffer
	line := func(s string) { b.WriteString(fold(s)) }
	line("BEGIN:VCALENDAR")
	line("VERSION:2.0")
	line("PRODID:-//" + icsText(o.From) + "//nearby//EN")
	line("CALSCALE:GREGORIAN")
	line("METHOD:PUBLISH")
	line("X-WR-CALNAME:" + icsText(o.Title))
	line("X-PUBLISHED-TTL:PT3H")
	line("REFRESH-INTERVAL;VALUE=DURATION:PT3H")
	host := strings.TrimPrefix(strings.TrimPrefix(o.SiteURL, "https://"), "http://")
	stamp := now.UTC().Format("20060102T150405Z")
	for _, r := range rows {
		line("BEGIN:VEVENT")
		line("UID:" + icsText(r.ID) + "@" + host)
		line("DTSTAMP:" + stamp)
		if r.DateOnly {
			d := r.Start.Format("20060102")
			line("DTSTART;VALUE=DATE:" + d)
			line("DTEND;VALUE=DATE:" + r.Start.AddDate(0, 0, 1).Format("20060102"))
		} else {
			line("DTSTART:" + r.Start.UTC().Format("20060102T150405Z"))
			end := r.End
			if end.IsZero() || !end.After(r.Start) {
				end = r.Start.Add(2 * time.Hour)
			}
			line("DTEND:" + end.UTC().Format("20060102T150405Z"))
		}
		line("SUMMARY:" + icsText(r.Title))
		loc := strings.Trim(strings.Join(nonEmpty(r.Venue, r.Address), ", "), ", ")
		if loc != "" {
			line("LOCATION:" + icsText(loc))
		}
		if r.Lat != 0 || r.Lon != 0 {
			line(fmt.Sprintf("GEO:%.6f;%.6f", r.Lat, r.Lon))
		}
		desc := strings.Join(nonEmpty(r.Excerpt, hostLine(r.Host), r.Price, r.URL), "\n\n")
		line("DESCRIPTION:" + icsText(desc))
		line("URL:" + r.URL)
		line("END:VEVENT")
	}
	line("END:VCALENDAR")
	return b.Bytes()
}

func hostLine(h string) string {
	if h == "" {
		return ""
	}
	return "Host: " + h
}

func nonEmpty(s ...string) []string {
	var out []string
	for _, x := range s {
		if strings.TrimSpace(x) != "" && !strings.Contains(strings.Join(out, " "), x) {
			out = append(out, x)
		}
	}
	return out
}

// icsText escapes text for an iCalendar value.
func icsText(s string) string {
	r := strings.NewReplacer(`\`, `\\`, ";", `\;`, ",", `\,`, "\r\n", `\n`, "\n", `\n`, "\r", `\n`)
	return r.Replace(s)
}

// fold cuts a content line into 75-octet pieces, never inside a UTF-8
// character, and ends it with CRLF.
func fold(s string) string {
	var b strings.Builder
	n := 0
	for _, r := range s {
		l := len(string(r))
		if n+l > 75 {
			b.WriteString("\r\n ")
			n = 1
		}
		b.WriteRune(r)
		n += l
	}
	b.WriteString("\r\n")
	return b.String()
}

// Atom is feed.xml: the FeedLen events nearby found most recently.
func Atom(rows []Row, o Options, now time.Time) []byte {
	rs := append([]Row(nil), rows...)
	sort.SliceStable(rs, func(i, j int) bool { return rs[i].FirstSeen.After(rs[j].FirstSeen) })
	if len(rs) > FeedLen {
		rs = rs[:FeedLen]
	}
	type link struct {
		Href string `xml:"href,attr"`
		Rel  string `xml:"rel,attr,omitempty"`
	}
	type text struct {
		Type string `xml:"type,attr,omitempty"`
		Body string `xml:",chardata"`
	}
	type entry struct {
		Title   string `xml:"title"`
		ID      string `xml:"id"`
		Link    link   `xml:"link"`
		Updated string `xml:"updated"`
		Summary text   `xml:"summary"`
	}
	type author struct {
		Name string `xml:"name"`
	}
	type feed struct {
		XMLName xml.Name `xml:"http://www.w3.org/2005/Atom feed"`
		Title   string   `xml:"title"`
		ID      string   `xml:"id"`
		Links   []link   `xml:"link"`
		Updated string   `xml:"updated"`
		Author  author   `xml:"author"`
		Entries []entry  `xml:"entry"`
	}
	f := feed{Title: o.Title + ": newly found", ID: o.SiteURL + "/", Updated: now.UTC().Format(time.RFC3339),
		Author: author{Name: o.From},
		Links:  []link{{Href: o.SiteURL + "/"}, {Href: o.SiteURL + "/feed.xml", Rel: "self"}}}
	for _, r := range rs {
		when := r.Start.Format("Mon Jan 2, 3:04pm")
		if r.DateOnly {
			when = r.Start.Format("Mon Jan 2")
		}
		sum := strings.Join(nonEmpty(when, strings.Join(nonEmpty(r.Venue, r.City), ", "), r.Price, r.Excerpt), " · ")
		f.Entries = append(f.Entries, entry{Title: r.Title, ID: "tag:" + strings.TrimPrefix(o.SiteURL, "https://") + ",2026:" + r.ID,
			Link: link{Href: r.URL}, Updated: r.FirstSeen.UTC().Format(time.RFC3339), Summary: text{Type: "text", Body: sum}})
	}
	out, _ := xml.MarshalIndent(f, "", " ")
	return append([]byte(xml.Header), out...)
}

func templateText(src string, b *bytes.Buffer, data any) error {
	return ttemplate.Must(ttemplate.New("r").Parse(src)).Execute(b, data)
}
