// Package syncer is one sync: ask every source, fold the same event from
// several sites into one, score what's promotional, place events without
// a point on the map, and write the snapshot the app reads.
package syncer

import (
	"fmt"
	"io"
	"log"
	"os"
	"sync"
	"time"

	"github.com/lcommit/nearby/internal/config"
	"github.com/lcommit/nearby/internal/event"
	"github.com/lcommit/nearby/internal/fetch"
	"github.com/lcommit/nearby/internal/geocode"
	"github.com/lcommit/nearby/internal/place"
	"github.com/lcommit/nearby/internal/promo"
	"github.com/lcommit/nearby/internal/sources"
	"github.com/lcommit/nearby/internal/store"
)

// ErrBusy is another sync already running.
var ErrBusy = fmt.Errorf("a sync is already running")

// Sources are the sites a sync can ask (tests swap in fakes).
var Sources = sources.All

// Run does one sync, logging to w.
func Run(cfg config.Config, w io.Writer) error {
	release, ok := store.Lock()
	if !ok {
		return ErrBusy
	}
	defer release()
	lg := log.New(w, "", log.LstdFlags)
	st := store.Status{Running: true, PID: os.Getpid(), Started: time.Now(), Doing: "starting"}
	store.SaveStatus(st)
	fail := func(err error) error {
		st.Running, st.Finished, st.Err, st.Doing = false, time.Now(), err.Error(), ""
		store.SaveStatus(st)
		return err
	}

	pl, err := place.Resolve(cfg.Place)
	if err != nil {
		return fail(err)
	}
	areas := place.Areas(pl, cfg.Areas)
	lg.Printf("sync for %s, %d days", pl, cfg.Days)
	if len(areas) > 1 {
		lg.Printf("areas: %v", areas[1:])
	}

	fc := fetch.New()
	fc.Log = lg.Printf
	c := sources.Ctx{
		C: fc, Place: pl, Terms: cfg.SearchTerms(), Days: cfg.Days,
		Now: time.Now(), Local: cfg.Local, PerQuery: cfg.PerQuery,
		Log: func(f string, a ...any) { lg.Printf(f, a...) },
	}

	prev, _ := store.LoadSnapshot()
	samePlace := prev != nil && prev.Place.City == pl.City
	type result struct {
		name string
		evs  []*event.Event
		err  error
		took time.Duration
		note string // not asked this time, and why
		wide bool   // read the whole window (else today and tomorrow)
	}
	states := store.LoadSourceStates()
	var mu sync.Mutex
	var wg sync.WaitGroup
	var results []result
	type job struct {
		s    sources.Source
		wide bool
	}
	var todo []job
	for _, s := range Sources {
		if !cfg.Has(s.Name) {
			continue
		}
		if s.Covers != nil && !covered(s, areas) {
			lg.Printf("%s: no listings for %s; skipped", s.Name, pl)
			continue
		}
		stt := states[s.Name]
		note := ""
		switch {
		case c.Now.Before(stt.RestUntil):
			note = "resting until " + stt.RestUntil.In(pl.Location()).Format("Mon 3:04pm") + " (it said no)"
		case c.Now.Before(stt.RetryAt):
			note = fmt.Sprintf("failed %d times in a row; next try after %s", stt.Fails, stt.RetryAt.In(pl.Location()).Format("Mon 3:04pm"))
		case s.Every > 0 && c.Now.Sub(stt.LastOK) < s.Every:
			note = "asked at " + stt.LastOK.In(pl.Location()).Format("3:04pm") + "; next after " + stt.LastOK.Add(s.Every).In(pl.Location()).Format("Mon 3:04pm")
		}
		if note != "" {
			lg.Printf("%s: not asked, %s", s.Name, note)
			results = append(results, result{name: s.Name, note: note})
			continue
		}
		// the whole window now and then; today and tomorrow every time
		wide := s.Wide == 0 || !samePlace || c.Now.Sub(stt.LastWide) >= s.Wide
		todo = append(todo, job{s, wide})
	}
	st.Doing = fmt.Sprintf("asking %d sources", len(todo))
	store.SaveStatus(st)
	done := 0
	for _, j := range todo {
		wg.Add(1)
		go func(s sources.Source, wide bool) {
			defer wg.Done()
			t0 := time.Now()
			// one area after another, so no site gets several at once
			var evs []*event.Event
			var err error
			sc := c
			sc.Wide = wide
			sc.DoneHosts = map[string]bool{}
			blocked := false
			for i, a := range areas {
				sc.Place = a
				sc.Primary = i == 0
				if i > 0 {
					sc.Local = nil
				}
				got, aerr := s.Fetch(sc)
				evs = append(evs, got...)
				if aerr != nil {
					lg.Printf("%s in %s: %v", s.Name, a, aerr)
					if err == nil {
						err = aerr
					}
					if fetch.IsBlocked(aerr) {
						blocked = true
						break // the other areas would only be turned away too
					}
				}
			}
			mu.Lock()
			defer mu.Unlock()
			stt := states[s.Name]
			switch {
			case blocked:
				stt.Rests++
				rest := restFor(stt.Rests)
				stt.RestUntil = time.Now().Add(rest)
				lg.Printf("%s: said no; leaving it alone for %s", s.Name, rest)
			case len(evs) > 0:
				stt.LastOK, stt.Rests, stt.Fails, stt.RetryAt = time.Now(), 0, 0, time.Time{}
				if wide && err == nil {
					stt.LastWide = stt.LastOK
				}
			default: // nothing back: back off, so it isn't re-asked (in full) every sync
				stt.Fails++
				stt.RetryAt = time.Now().Add(retryFor(stt.Fails))
				lg.Printf("%s: nothing back (%v); next try in %s", s.Name, err, retryFor(stt.Fails))
			}
			states[s.Name] = stt
			if len(evs) > 0 && !blocked {
				err = nil // some areas answered
			}
			results = append(results, result{name: s.Name, evs: evs, err: err, took: time.Since(t0), wide: wide})
			done++
			st.Doing = fmt.Sprintf("asked %d of %d sources", done, len(todo))
			store.SaveStatus(st)
			span := "the whole window"
			if !wide {
				span = "today and tomorrow"
			}
			if err != nil {
				lg.Printf("%s: %v", s.Name, err)
			} else {
				lg.Printf("%s: %d events (%s) in %s", s.Name, len(evs), span, time.Since(t0).Round(time.Second))
			}
		}(j.s, j.wide)
	}
	wg.Wait()

	store.SaveSourceStates(states)

	nearUntil := c.NearUntil()
	snap := &store.Snapshot{Place: pl, SyncedAt: time.Now(), Sources: map[string]store.SourceResult{}}
	var all []*event.Event
	got := 0
	for _, r := range results {
		sr := store.SourceResult{N: len(r.evs), Took: r.took.Round(time.Second).String(), Note: r.note}
		if r.err != nil {
			sr.Err = r.err.Error()
		}
		if r.note != "" {
			sr.Took = ""
		}
		all = append(all, r.evs...)
		got += len(r.evs)
		// a source that failed keeps what it had last time (still to come);
		// one that read only today and tomorrow keeps what it had after that
		if samePlace {
			kept := keep(prev.Events, r.name, r.err != nil || r.note != "", r.wide, nearUntil, c.Now)
			all = append(all, kept...)
			sr.Kept = len(kept)
		}
		snap.Sources[r.name] = sr
	}
	if got == 0 && len(all) == 0 {
		return fail(fmt.Errorf("no source answered; kept the last events"))
	}

	var near []*event.Event
	for _, e := range all {
		e.Clean()
		if e.Title == "" || e.Online {
			continue
		}
		if e.Lat != 0 && !nearAny(e, areas, cfg.RadiusKm) {
			continue // too far
		}
		near = append(near, e)
	}
	counts := promo.NewCounts(near)
	counts.City = pl.City
	merged := Fold(prev, near, snap.SyncedAt)
	for _, e := range merged {
		e.Promo, e.Why = promo.Score(e, counts)
	}
	// events with only an address or a town: a point (or a circle) on the map
	st.Doing = "placing events on the map"
	store.SaveStatus(st)
	gc := geocode.New(store.GeocodePath())
	placed := gc.Locate(merged, areas, cfg.RadiusKm, GeocodeBudget, true)
	if err := gc.Save(); err != nil {
		lg.Printf("geocode cache: %v", err)
	}
	if gc.Asked() > 0 || placed > 0 {
		lg.Printf("placed %d events from their address (%d lookups)", placed, gc.Asked())
	}
	event.SortByStart(merged)
	snap.Events = merged
	if err := store.SaveSnapshot(snap); err != nil {
		return fail(err)
	}
	lg.Printf("wrote %d events (%d listings before folding duplicates)", len(merged), len(near))
	st.Running, st.Finished, st.Doing, st.Err = false, time.Now(), "", ""
	store.SaveStatus(st)
	return nil
}

func covered(s sources.Source, areas []place.Place) bool {
	for _, a := range areas {
		if s.Covers(a) {
			return true
		}
	}
	return false
}

// Fold makes this sync's events from its listings: each posting's first
// sighting carried over from the last snapshot, then the postings of one
// event folded together (event.Merge).
func Fold(prev *store.Snapshot, listings []*event.Event, now time.Time) []*event.Event {
	firstSeen := map[string]time.Time{}
	if prev != nil {
		for _, e := range prev.Events {
			for _, p := range e.AllPostings() {
				t := p.FirstSeen
				if t.IsZero() {
					t = e.FirstSeen
				}
				firstSeen[p.ID] = t
				firstSeen["url:"+p.URL] = t
			}
		}
	}
	for _, e := range listings {
		if t, ok := firstSeen[e.ID]; ok && !t.IsZero() {
			e.FirstSeen = t
		} else if t, ok := firstSeen["url:"+e.URL]; ok && !t.IsZero() {
			e.FirstSeen = t
		} else {
			e.FirstSeen = now
		}
	}
	return event.Merge(listings)
}

// GeocodeBudget is how many addresses one sync looks up (one a second):
// the rest wait for the next sync; the answers are kept.
const GeocodeBudget = 150

// restFor is how long to leave a site alone after its nth refusal in a
// row: 6 hours, doubling, at most two days.
func restFor(n int) time.Duration {
	if n < 1 {
		n = 1
	}
	if n > 4 {
		return 48 * time.Hour
	}
	return 6 * time.Hour << (n - 1)
}

// retryFor is how long to wait after the nth sync in a row that got
// nothing from a source: 25 minutes, doubling, at most 6 hours.
func retryFor(n int) time.Duration {
	return min(25*time.Minute<<min(max(n-1, 0), 4), 6*time.Hour)
}

// nearAny is within radius of any area.
func nearAny(e *event.Event, areas []place.Place, km float64) bool {
	for _, a := range areas {
		if a.Lat == 0 || place.Km(a.Lat, a.Lon, e.Lat, e.Lon) <= km {
			return true
		}
	}
	return false
}

// keep is what a source keeps from the last snapshot: everything still to
// come when it failed or wasn't asked; when it read only today and
// tomorrow, what it had after that; nothing when it read the whole window.
func keep(prev []*event.Event, src string, failed, wide bool, nearUntil, now time.Time) []*event.Event {
	if !failed && wide {
		return nil
	}
	var out []*event.Event
	for _, c := range prev {
		for _, e := range c.AllPostings() { // its own postings, wherever they were folded
			if keptFrom(e, src) && !e.Over(now) && (failed || !e.Start.Before(nearUntil)) {
				p := *e
				p.Postings, p.Also = nil, nil
				out = append(out, &p)
			}
		}
	}
	return out
}

// keptFrom: e came from src ("local" is every DoStuff city site).
func keptFrom(e *event.Event, src string) bool {
	if src == "local" {
		for _, s := range sources.All {
			if s.Name != "local" && e.Source == s.Name {
				return false
			}
		}
		return true
	}
	return e.Source == src
}
