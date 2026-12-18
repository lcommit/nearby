package ui

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/lcommit/nearby/internal/config"
	"github.com/lcommit/nearby/internal/event"
	"github.com/lcommit/nearby/internal/store"
	"github.com/lcommit/nearby/internal/syncer"
)

type screen int

const (
	listScreen screen = iota
	detailScreen
	helpScreen
)

// Model is the app.
type Model struct {
	cfg  config.Config
	snap *store.Snapshot
	now  func() time.Time
	loc  *time.Location

	f      Filter
	evs    []*event.Event // what the filter lets through
	cur    int            // selected event
	top    int            // first list line shown
	screen screen
	back   screen // where help returns to
	scroll int    // detail scroll

	searching bool
	query     string

	dismissed     store.Dismissed // x: out of the list, on this computer only
	showDismissed bool            // X: show them again, greyed
	lastDismissed string          // u undoes this one

	picking   bool   // the "when" picker is open
	pickCur   int    // its selected line
	dating    bool   // typing dates for "Dates…"
	dateQuery string // what's typed

	syncing bool
	doing   string
	toast   string
	toastAt time.Time

	w, h int
	st   styles
}

// New is the app over cfg, reading the last snapshot.
func New(cfg config.Config) *Model {
	m := &Model{cfg: cfg, now: time.Now, loc: time.Local, w: 80, h: 24, st: newStyles(true)}
	if cfg.Place != nil {
		m.loc = cfg.Place.Location()
	}
	m.dismissed = store.LoadDismissed(m.now())
	m.reload()
	return m
}

// Run starts the app in the terminal.
func Run(cfg config.Config) error {
	_, err := tea.NewProgram(New(cfg)).Run()
	return err
}

func (m *Model) reload() {
	snap, err := store.LoadSnapshot()
	if err == nil {
		m.snap = snap
		if snap.Place.TZ != "" {
			m.loc = snap.Place.Location()
		}
	}
	m.refilter()
}

// refilter applies the filter again, keeping the selected event when it's
// still there.
func (m *Model) refilter() {
	var keep string
	if e := m.selected(); e != nil {
		keep = e.ID
	}
	var all []*event.Event
	if m.snap != nil {
		all = m.snap.Events
	}
	m.evs = Apply(all, m.f, m.cfg, m.now(), m.loc)
	if !m.showDismissed && len(m.dismissed) > 0 {
		kept := m.evs[:0:0]
		for _, e := range m.evs {
			if _, gone := m.dismissed[e.ID]; !gone {
				kept = append(kept, e)
			}
		}
		m.evs = kept
	}
	m.cur = 0
	for i, e := range m.evs {
		if e.ID == keep {
			m.cur = i
		}
	}
	m.top = 0
}

func (m *Model) selected() *event.Event {
	if m.cur >= 0 && m.cur < len(m.evs) {
		return m.evs[m.cur]
	}
	return nil
}

type tickMsg time.Time
type syncDoneMsg struct{ err error }

func tick() tea.Cmd { return tea.Tick(time.Second, func(t time.Time) tea.Msg { return tickMsg(t) }) }

// Init asks the terminal for its background, for the light or dark theme.
func (m *Model) Init() tea.Cmd { return tea.Batch(tea.RequestBackgroundColor, tick()) }

// Update handles a message.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
	case tea.BackgroundColorMsg:
		m.st = newStyles(msg.IsDark())
	case tickMsg:
		if m.syncing {
			if st := store.LoadStatus(); st.Doing != "" {
				m.doing = st.Doing
			}
		}
		return m, tick()
	case syncDoneMsg:
		m.syncing, m.doing = false, ""
		if msg.err != nil {
			m.say("sync: " + msg.err.Error())
		} else {
			m.reload()
			m.say(fmt.Sprintf("synced: %d events", len(m.evs)))
		}
	case tea.KeyPressMsg:
		return m, m.key(msg.String())
	}
	return m, nil
}

func (m *Model) say(s string) { m.toast, m.toastAt = s, m.now() }

// key handles a key press by its name ("j", "enter", "ctrl+c").
func (m *Model) key(k string) tea.Cmd {
	if k == "ctrl+c" {
		return tea.Quit
	}
	if m.searching {
		return m.searchKey(k)
	}
	if m.dating {
		return m.dateKey(k)
	}
	if m.picking {
		return m.pickKey(k)
	}
	if k == "q" {
		return tea.Quit
	}
	if m.screen == helpScreen {
		if k == "esc" || k == "?" {
			m.screen = m.back
		}
		return nil
	}
	if k == "?" {
		m.back, m.screen = m.screen, helpScreen
		return nil
	}
	switch k {
	case "o":
		if e := m.selected(); e != nil {
			if err := OpenURL(e.URL); err != nil {
				m.say("couldn't open it: " + err.Error())
			} else {
				m.say("opened in your browser")
			}
		}
		return nil
	case "s":
		return m.startSync()
	}
	if m.screen == detailScreen {
		return m.detailKey(k)
	}
	return m.listKey(k)
}

func (m *Model) listKey(k string) tea.Cmd {
	switch k {
	case "j", "down":
		m.move(1)
	case "k", "up":
		m.move(-1)
	case "pgdown", "ctrl+d", "space":
		m.move(m.listHeight() / 2)
	case "pgup", "ctrl+u":
		m.move(-m.listHeight() / 2)
	case "g", "home":
		m.move(-len(m.evs))
	case "G", "end":
		m.move(len(m.evs))
	case "enter":
		if m.selected() != nil {
			m.screen, m.scroll = detailScreen, 0
		}
	case "/":
		m.searching, m.query = true, strings.Join(m.f.Words, " ")
	case "esc":
		if len(m.f.Words) > 0 {
			m.f.Words = nil
			m.refilter()
		}
	case "t":
		m.picking, m.pickCur = true, int(m.f.When)
	case "x":
		m.toggleDismiss()
	case "u":
		m.undoDismiss()
	case "X":
		m.showDismissed = !m.showDismissed
		m.refilter()
		if m.showDismissed {
			m.say(fmt.Sprintf("showing %d dismissed (✕): x brings one back · X hides them", m.dismissedHere()))
		}
	case "l":
		m.f.Lens = m.nextLens()
		m.refilter()
	case "f":
		m.f.Free = !m.f.Free
		m.refilter()
	case "p":
		m.f.ShowPromo = !m.f.ShowPromo
		m.refilter()
	}
	return nil
}

// toggleDismiss puts the selected event out of the list, or back when it
// was dismissed (seen with X).
func (m *Model) toggleDismiss() {
	e := m.selected()
	if e == nil {
		return
	}
	if _, gone := m.dismissed[e.ID]; gone {
		delete(m.dismissed, e.ID)
		m.lastDismissed = ""
		m.say("back in the list: " + e.Title)
	} else {
		m.dismissed[e.ID] = store.DismissedEvent{Title: e.Title, At: m.now(), Ends: e.Ends()}
		m.lastDismissed = e.ID
		m.say("dismissed: u undoes it · X shows dismissed ones")
	}
	if err := m.dismissed.Save(); err != nil {
		m.say("couldn't save that: " + err.Error())
	}
	cur := m.cur
	m.refilter()
	if !m.showDismissed {
		m.cur = min(cur, max(0, len(m.evs)-1))
	}
}

// undoDismiss brings back the last event dismissed.
func (m *Model) undoDismiss() {
	id := m.lastDismissed
	if _, gone := m.dismissed[id]; id == "" || !gone {
		m.say("nothing to undo")
		return
	}
	title := m.dismissed[id].Title
	delete(m.dismissed, id)
	m.lastDismissed = ""
	if err := m.dismissed.Save(); err != nil {
		m.say("couldn't save that: " + err.Error())
	}
	m.refilter()
	for i, e := range m.evs {
		if e.ID == id {
			m.cur = i
		}
	}
	m.say("back in the list: " + title)
}

// dismissedHere counts the dismissed events the filter would show.
func (m *Model) dismissedHere() int {
	if m.snap == nil {
		return 0
	}
	n := 0
	for _, e := range Apply(m.snap.Events, m.f, m.cfg, m.now(), m.loc) {
		if _, gone := m.dismissed[e.ID]; gone {
			n++
		}
	}
	return n
}

// pickKey: the "when" picker, one line per When (Pickable).
func (m *Model) pickKey(k string) tea.Cmd {
	switch k {
	case "esc", "t":
		m.picking = false
	case "j", "down":
		m.pickCur = min(m.pickCur+1, len(whenNames)-1)
	case "k", "up":
		m.pickCur = max(m.pickCur-1, 0)
	case "enter", "space":
		m.choose(When(m.pickCur))
	default:
		if len(k) == 1 && k[0] >= '1' && int(k[0]-'1') < len(whenNames) {
			m.choose(When(k[0] - '1'))
		}
	}
	return nil
}

func (m *Model) choose(w When) {
	m.picking = false
	if w == Range {
		m.dating, m.dateQuery = true, ""
		return
	}
	m.f.When = w
	m.refilter()
}

// dateKey: typing the days for "Dates…".
func (m *Model) dateKey(k string) tea.Cmd {
	switch k {
	case "esc":
		m.dating = false
		m.picking = true
	case "enter":
		from, to, err := ParseDates(m.dateQuery, m.now(), m.loc)
		if err != nil {
			m.say(err.Error())
			return nil
		}
		m.dating = false
		m.f.When, m.f.From, m.f.To = Range, from, to
		m.refilter()
	case "backspace":
		if r := []rune(m.dateQuery); len(r) > 0 {
			m.dateQuery = string(r[:len(r)-1])
		}
	case "space":
		m.dateQuery += " "
	default:
		if r := []rune(k); len(r) == 1 {
			m.dateQuery += k
		}
	}
	return nil
}

func (m *Model) nextLens() string {
	names := []string{""}
	for _, l := range m.cfg.Lenses {
		names = append(names, l.Name)
	}
	for i, n := range names {
		if n == m.f.Lens {
			return names[(i+1)%len(names)]
		}
	}
	return ""
}

func (m *Model) searchKey(k string) tea.Cmd {
	switch k {
	case "esc":
		m.searching = false
	case "enter":
		m.searching = false
		m.f.Words = strings.Fields(m.query)
		m.refilter()
	case "backspace":
		if r := []rune(m.query); len(r) > 0 {
			m.query = string(r[:len(r)-1])
		}
	case "space":
		m.query += " "
	default:
		if r := []rune(k); len(r) == 1 {
			m.query += k
		}
	}
	return nil
}

func (m *Model) detailKey(k string) tea.Cmd {
	switch k {
	case "esc", "backspace", "h", "left":
		m.screen = listScreen
	case "j", "down":
		m.scroll++
	case "k", "up":
		m.scroll = max(0, m.scroll-1)
	case "space", "pgdown":
		m.scroll += m.h / 2
	case "pgup":
		m.scroll = max(0, m.scroll-m.h/2)
	case "n":
		m.move(1)
		m.scroll = 0
	case "N":
		m.move(-1)
		m.scroll = 0
	}
	return nil
}

func (m *Model) move(d int) {
	if len(m.evs) == 0 {
		return
	}
	m.cur = min(max(m.cur+d, 0), len(m.evs)-1)
}

// SyncFunc runs a sync (tests swap it out).
var SyncFunc = func(cfg config.Config) error {
	f, err := os.OpenFile(store.LogPath(), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		os.MkdirAll(store.Dir(), 0o700)
		if f, err = os.OpenFile(store.LogPath(), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600); err != nil {
			return err
		}
	}
	defer f.Close()
	return syncer.Run(cfg, f)
}

func (m *Model) startSync() tea.Cmd {
	if m.syncing {
		m.say("a sync is already running")
		return nil
	}
	m.syncing, m.doing = true, "starting"
	cfg := m.cfg
	return func() tea.Msg { return syncDoneMsg{SyncFunc(cfg)} }
}

// OpenURL opens u in the browser (tests swap it out).
var OpenURL = func(u string) error {
	if !strings.HasPrefix(u, "https://") && !strings.HasPrefix(u, "http://") {
		return fmt.Errorf("not a web link: %q", u)
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", u)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", u)
	default:
		cmd = exec.Command("xdg-open", u)
	}
	return cmd.Start()
}
