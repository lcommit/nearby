package ui

import (
	"fmt"
	"image/color"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/lcommit/nearby/internal/event"
	"github.com/lcommit/nearby/internal/place"
	"github.com/lcommit/nearby/internal/promo"
)

// styles are the app's few colours, for a light or a dark terminal.
type styles struct {
	title, day, dim, accent, sel, key, warn lipgloss.Style
}

func newStyles(dark bool) styles {
	ld := lipgloss.LightDark(dark)
	c := func(light, dark string) color.Color { return ld(lipgloss.Color(light), lipgloss.Color(dark)) }
	return styles{
		title:  lipgloss.NewStyle().Bold(true),
		day:    lipgloss.NewStyle().Bold(true).Foreground(c("#7a4b00", "#f0b45a")),
		dim:    lipgloss.NewStyle().Foreground(c("#6b6b6b", "#8a8a8a")),
		accent: lipgloss.NewStyle().Foreground(c("#1f5fbf", "#7fb2ff")),
		sel:    lipgloss.NewStyle().Background(c("#dfe8f7", "#24344f")),
		key:    lipgloss.NewStyle().Bold(true).Foreground(c("#1f5fbf", "#7fb2ff")),
		warn:   lipgloss.NewStyle().Foreground(c("#a12d2d", "#ff8a80")),
	}
}

// View draws the screen.
func (m *Model) View() tea.View {
	var body string
	switch m.screen {
	case detailScreen:
		body = m.detailView()
	case helpScreen:
		body = m.helpView()
	default:
		body = m.listView()
	}
	v := tea.NewView(fitScreen(body, m.w, m.h))
	v.AltScreen = true
	return v
}

func (m *Model) listHeight() int { return max(1, m.h-3) }

// listView: a title line, the events grouped by day, a status line and
// the footer.
func (m *Model) listView() string {
	now := m.now()
	var lines []string
	sel := -1
	var day string
	for i, e := range m.evs {
		if d := DayTitle(dayKey(e, now, m.loc), now, m.loc); d != day {
			day = d
			if len(lines) > 0 {
				lines = append(lines, "")
			}
			lines = append(lines, m.st.day.Render(d))
		}
		if i == m.cur {
			sel = len(lines)
		}
		lines = append(lines, m.row(e, i == m.cur, now))
	}
	if len(m.evs) == 0 {
		lines = m.emptyLines()
	}
	if m.picking || m.dating {
		return m.pickerView()
	}
	h := m.listHeight()
	// keep the selected line in view, with its day heading when it fits
	if sel >= 0 {
		if sel < m.top+1 {
			m.top = max(0, sel-2)
		}
		if sel >= m.top+h {
			m.top = sel - h + 1
		}
	}
	m.top = min(m.top, max(0, len(lines)-h))
	end := min(len(lines), m.top+h)
	shown := lines[m.top:end]
	for len(shown) < h {
		shown = append(shown, "")
	}
	return strings.Join(append(append([]string{m.header()}, shown...), m.statusLine(), m.footer(listHints)), "\n")
}

func (m *Model) emptyLines() []string {
	switch {
	case m.snap == nil:
		return []string{"", "  No events yet. Press " + m.st.key.Render("s") + " to look for some (it takes a minute or two)."}
	case !m.showDismissed && m.dismissedHere() > 0 && len(m.f.Words) == 0:
		return []string{"", "  You've dismissed everything here. " + m.st.key.Render("X") + " shows them again; " + m.st.key.Render("t") + " picks other days."}
	case len(m.f.Words) > 0 || m.f.Lens != "" || m.f.Free || m.f.When != All:
		return []string{"", "  Nothing matches. " + m.st.key.Render("esc") + " clears the search; " + m.st.key.Render("t l f") + " change the filters."}
	}
	return []string{"", "  Nothing coming up. Press " + m.st.key.Render("s") + " to look again."}
}

// header: where, and what the list is showing.
func (m *Model) header() string {
	where := "nearby"
	if m.snap != nil && m.snap.Place.City != "" {
		where = "nearby · " + m.snap.Place.String()
	} else if m.cfg.Place != nil {
		where = "nearby · " + m.cfg.Place.City
	}
	var on []string
	on = append(on, m.f.Label())
	if m.f.Lens != "" {
		on = append(on, m.f.Lens)
	}
	if m.f.Free {
		on = append(on, "free")
	}
	if m.f.ShowPromo {
		on = append(on, "+promotional")
	}
	if n := m.dismissedHere(); n > 0 {
		if m.showDismissed {
			on = append(on, fmt.Sprintf("+%d dismissed", n))
		} else {
			on = append(on, fmt.Sprintf("%d dismissed", n))
		}
	}
	if len(m.f.Words) > 0 {
		on = append(on, "“"+strings.Join(m.f.Words, " ")+"”")
	}
	right := fmt.Sprintf("%s · %d", strings.Join(on, " · "), len(m.evs))
	return spread(m.st.title.Render(where), m.st.dim.Render(right), m.w)
}

// row is one event: time, title, then place and price, dim.
func (m *Model) row(e *event.Event, selected bool, now time.Time) string {
	when := pad(WhenText(e, now, m.loc), 8)
	var extra []string
	if e.Venue != "" {
		extra = append(extra, e.Venue)
	}
	if d := m.distance(e); d != "" {
		extra = append(extra, d)
	}
	if e.Price != "" {
		extra = append(extra, e.Price)
	}
	if e.Promo >= promo.Hide {
		extra = append(extra, "promotional")
	}
	title := e.Title
	_, gone := m.dismissed[e.ID]
	if gone {
		title = "✕ " + title
	}
	rest := strings.Join(extra, " · ")
	avail := max(10, m.w-2-8-1)
	if lipgloss.Width(title)+2+lipgloss.Width(rest) > avail {
		tw := max(avail*3/5, avail-lipgloss.Width(rest)-2)
		title = ansi.Truncate(title, tw, "…")
	}
	restW := max(0, avail-lipgloss.Width(title)-2)
	line := "  " + when + " " + title
	if rest != "" && restW > 3 {
		line += "  " + m.st.dim.Render(ansi.Truncate(rest, restW, "…"))
	}
	if gone && !selected {
		line = m.st.dim.Render(ansi.Strip(line))
	}
	if selected {
		line = m.st.sel.Render(pad("▌ "+strings.TrimPrefix(line, "  "), m.w))
	}
	return line
}

func (m *Model) distance(e *event.Event) string {
	if m.snap == nil || e.Lat == 0 || m.snap.Place.Lat == 0 {
		return ""
	}
	km := place.Km(m.snap.Place.Lat, m.snap.Place.Lon, e.Lat, e.Lon)
	s := m.snap.Place.DistanceText(km)
	if e.ApproxKm > 0 {
		s = "~" + s
	}
	return s
}

// statusLine: the search box while typing, else a message, the sync, or
// when the events were found.
func (m *Model) statusLine() string {
	switch {
	case m.searching:
		return m.st.key.Render("/") + " " + m.query + "█  " + m.st.dim.Render("enter search · esc cancel")
	case m.toast != "" && m.now().Sub(m.toastAt) < 5*time.Second:
		return m.st.accent.Render(ansi.Truncate(m.toast, m.w, "…"))
	case m.syncing:
		return m.st.accent.Render("syncing… " + m.doing)
	case m.snap != nil:
		return m.st.dim.Render("found " + ago(m.now().Sub(m.snap.SyncedAt)) + " · " + m.sourcesNote())
	}
	return ""
}

// sourcesNote: which sources said no or failed last time.
func (m *Model) sourcesNote() string {
	var bad []string
	for name, r := range m.snap.Sources {
		if r.Err != "" || r.Note != "" {
			bad = append(bad, name)
		}
	}
	if len(bad) == 0 {
		return fmt.Sprintf("%d sources", len(m.snap.Sources))
	}
	return fmt.Sprintf("%d sources, %d not this time (%s)", len(m.snap.Sources), len(bad), strings.Join(sorted(bad), ", "))
}

func ago(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%d min ago", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%d h ago", int(d.Hours()))
	}
	return fmt.Sprintf("%d days ago", int(d.Hours()/24))
}

// detailView: everything about the selected event, scrollable.
func (m *Model) detailView() string {
	e := m.selected()
	if e == nil {
		m.screen = listScreen
		return m.listView()
	}
	now := m.now()
	w := max(20, min(m.w-4, 100))
	var b []string
	add := func(label, v string) {
		if strings.TrimSpace(v) != "" {
			b = append(b, m.st.dim.Render(pad(label, 8))+wrap(v, w-8, 8))
		}
	}
	b = append(b, m.st.title.Render(wrap(e.Title, w, 0)), "")
	add("when", m.whenLong(e, now))
	add("where", strings.Join(nonEmpty(e.Venue, e.Address, e.Area, m.distance(e)), " · "))
	add("host", e.Host)
	add("price", e.Price)
	if e.Going > 0 {
		add("going", fmt.Sprint(e.Going))
	}
	add("repeats", e.Series)
	add("tags", strings.Join(e.Tags, ", "))
	if e.Promo >= promo.Hide {
		b = append(b, "", m.st.warn.Render("Looks promotional:")+" "+m.st.dim.Render(strings.Join(e.Why, "; ")))
	}
	desc := e.Desc
	if strings.TrimSpace(desc) == "" {
		desc = e.Summary
	}
	if desc != "" {
		b = append(b, "")
		for _, p := range strings.Split(desc, "\n") {
			b = append(b, wrap(p, w, 0))
		}
	}
	b = append(b, "", m.st.dim.Render("links"))
	seen := map[string]bool{}
	for _, p := range e.AllPostings() {
		if p.URL != "" && !seen[p.URL] {
			seen[p.URL] = true
			b = append(b, "  "+pad(p.Source, 11)+m.st.accent.Render(p.URL))
		}
	}
	for _, u := range e.Also {
		if !seen[u] {
			seen[u] = true
			b = append(b, "  "+pad("", 11)+m.st.accent.Render(u))
		}
	}
	lines := strings.Split(strings.Join(b, "\n"), "\n")
	h := max(1, m.h-2)
	m.scroll = min(m.scroll, max(0, len(lines)-h))
	shown := lines[m.scroll:min(len(lines), m.scroll+h)]
	for i := range shown {
		shown[i] = "  " + shown[i]
	}
	for len(shown) < h {
		shown = append(shown, "")
	}
	return strings.Join(append(shown, m.statusOrBlank(), m.footer(detailHints)), "\n")
}

func (m *Model) statusOrBlank() string {
	if m.toast != "" && m.now().Sub(m.toastAt) < 5*time.Second || m.syncing {
		return m.statusLine()
	}
	return ""
}

func (m *Model) whenLong(e *event.Event, now time.Time) string {
	s := e.Start.In(m.loc)
	day := DayTitle(s, now, m.loc)
	if e.NoTime {
		return day + ", time not listed"
	}
	out := day + ", " + Clock(s)
	if !e.End.IsZero() && e.End.After(e.Start) {
		en := e.End.In(m.loc)
		if en.YearDay() == s.YearDay() && en.Year() == s.Year() {
			out += " – " + Clock(en)
		} else {
			out += " – " + en.Format("Mon Jan 2 ") + Clock(en)
		}
	}
	if e.Live(now) {
		out += " (on now)"
	}
	return out
}

var helpKeys = [][2]string{
	{"j k ↑ ↓", "move"},
	{"enter", "the event's details"},
	{"o", "open the event's page in your browser"},
	{"/", "search (all words must match); esc clears it"},
	{"t", "when: any time, today, tomorrow, this weekend, the next 7 or 30 days, or dates you type"},
	{"l", "lens: every topic, or one from your config"},
	{"f", "free events only"},
	{"p", "show promotional listings too (hidden by default)"},
	{"x", "dismiss the event (out of your list; on this computer only)"},
	{"u", "undo the last dismiss"},
	{"X", "show dismissed events (✕); x on one brings it back"},
	{"s", "look for events now, in the background"},
	{"n N", "next / previous event (in details)"},
	{"esc", "back"},
	{"?", "this help"},
	{"q", "quit"},
}

func (m *Model) helpView() string {
	b := []string{m.st.title.Render("nearby: events near you, now and soon"), ""}
	for _, k := range helpKeys {
		b = append(b, "  "+m.st.key.Render(pad(k[0], 10))+k[1])
	}
	b = append(b, "", m.st.dim.Render("  Each event belongs to the site that listed it: sign up and check details there."))
	lines := b
	h := max(1, m.h-1)
	if len(lines) > h {
		lines = lines[:h]
	}
	for len(lines) < h {
		lines = append(lines, "")
	}
	return strings.Join(append(lines, m.footer([][2]string{{"esc", "back"}, {"q", "quit"}})), "\n")
}

var whenHints = [][2]string{{"enter", "choose"}, {"1–7", "that one"}, {"esc", "back"}}
var dateHints = [][2]string{{"enter", "show those days"}, {"esc", "back"}}

// pickerView: the "when" choices, or the box for typing dates.
func (m *Model) pickerView() string {
	b := []string{m.header(), ""}
	hints := whenHints
	if m.dating {
		b = append(b, "  "+m.st.title.Render("Which days?"), "",
			"  "+m.dateQuery+"█", "",
			m.st.dim.Render("  One day: dec 20 · 12/20 · 2026-12-20"),
			m.st.dim.Render("  A span:  dec 20 - 27 · dec 20 to jan 3 · 12/20-12/27"))
		hints = dateHints
	} else {
		b = append(b, "  "+m.st.title.Render("When?"), "")
		for i, name := range whenNames {
			label := name
			if When(i) == Range {
				label = "Pick dates…"
			}
			mark := "  "
			if When(i) == m.f.When {
				mark = "• "
			}
			line := fmt.Sprintf("  %s %s %s", m.st.key.Render(fmt.Sprint(i+1)), mark, label)
			if i == m.pickCur {
				line = m.st.sel.Render(pad(line, max(30, min(m.w, 40))))
			}
			b = append(b, line)
		}
	}
	h := max(1, m.h-2)
	for len(b) < h {
		b = append(b, "")
	}
	if len(b) > h {
		b = b[:h]
	}
	return strings.Join(append(b, m.statusLine(), m.footer(hints)), "\n")
}

var listHints = [][2]string{{"enter", "details"}, {"o", "open"}, {"x", "dismiss"}, {"/", "search"}, {"t", "when"}, {"l", "lens"}, {"f", "free"}, {"p", "promo"}, {"s", "sync"}, {"q", "quit"}}
var detailHints = [][2]string{{"o", "open"}, {"j k", "scroll"}, {"n N", "next/prev"}, {"esc", "back"}, {"q", "quit"}}

// footer is the hints that fit in the width, always ending in "? help":
// hints are dropped from the end until the rest fits.
func (m *Model) footer(hints [][2]string) string {
	render := func(hs [][2]string) string {
		var parts []string
		for _, h := range append(append([][2]string(nil), hs...), [2]string{"?", "help"}) {
			parts = append(parts, m.st.key.Render(h[0])+" "+m.st.dim.Render(h[1]))
		}
		return strings.Join(parts, m.st.dim.Render("  "))
	}
	for n := len(hints); n >= 0; n-- {
		if s := render(hints[:n]); lipgloss.Width(s) <= m.w {
			return s
		}
	}
	return ansi.Truncate(render(nil), m.w, "")
}

// fitScreen cuts or pads s to exactly h lines of at most w cells.
func fitScreen(s string, w, h int) string {
	lines := strings.Split(s, "\n")
	if len(lines) > h {
		lines = lines[:h]
	}
	for i, l := range lines {
		if lipgloss.Width(l) > w {
			lines[i] = ansi.Truncate(l, w, "")
		}
	}
	return strings.Join(lines, "\n")
}

// spread puts left and right at either end of a w-wide line.
func spread(left, right string, w int) string {
	gap := w - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 1 {
		return ansi.Truncate(left+" "+right, w, "…")
	}
	return left + strings.Repeat(" ", gap) + right
}

func pad(s string, w int) string {
	if n := lipgloss.Width(s); n < w {
		return s + strings.Repeat(" ", w-n)
	}
	return s
}

// wrap word-wraps s to w cells, indenting the lines after the first.
func wrap(s string, w, indent int) string {
	if w < 10 {
		return s
	}
	return strings.ReplaceAll(ansi.Wordwrap(s, w, ""), "\n", "\n"+strings.Repeat(" ", indent))
}

func nonEmpty(s ...string) []string {
	var out []string
	for _, x := range s {
		if strings.TrimSpace(x) != "" {
			out = append(out, x)
		}
	}
	return out
}

func sorted(s []string) []string {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
	return s
}
