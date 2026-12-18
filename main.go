// nearby: events near you, now and soon.
package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/lcommit/nearby/internal/config"
	"github.com/lcommit/nearby/internal/fetch"
	"github.com/lcommit/nearby/internal/place"
	"github.com/lcommit/nearby/internal/publish"
	"github.com/lcommit/nearby/internal/store"
	"github.com/lcommit/nearby/internal/syncer"
	"github.com/lcommit/nearby/internal/ui"
)

const usage = `nearby: events near you, now and soon

  nearby                the list (? in it shows the keys)
  nearby init           write a config for your town (asks for city, region, lat, lon)
                        flags: --city NAME --region NAME --lat N --lon N [--tz ZONE] [--force]
  nearby sync           look for events now (a minute or two; s in the list does it too)
  nearby ls [words]     what's on in the next 7 days, as text, matching all the words
                        flags: --today --tomorrow --weekend --month --all --free
                        --dates="dec 20 - 27"
  nearby publish DIR    make a static site of the events in DIR: a page, CSV, JSON,
                        .ics, an Atom feed and a README (private gatherings left out)
  nearby where          the place in your config, and a guess from your internet
                        address (asks ipinfo.io; only when you run this)
  nearby help           this

Config: ` + "%s" + ` (NEARBY_CONFIG overrides)
Data:   ` + "%s" + ` (NEARBY_DATA overrides)
More:   https://github.com/lcommit/nearby
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, in io.Reader, out, errw io.Writer) int {
	cmd := ""
	if len(args) > 0 {
		cmd, args = args[0], args[1:]
	}
	for _, a := range args {
		if a == "-h" || a == "--help" {
			cmd = "help"
		}
	}
	var err error
	switch cmd {
	case "help", "-h", "--help":
		fmt.Fprintf(out, usage, config.Path(), store.Dir())
		return 0
	case "init":
		err = initCmd(args, in, out)
	case "where":
		err = whereCmd(out)
	case "", "sync", "ls", "publish":
		var cfg config.Config
		cfg, err = config.Load()
		if err != nil {
			break
		}
		switch cmd {
		case "":
			err = ui.Run(cfg)
		case "sync":
			err = syncCmd(cfg, errw)
		case "ls":
			err = lsCmd(cfg, args, out)
		case "publish":
			err = publishCmd(cfg, args, out)
		}
	default:
		fmt.Fprintf(errw, "nearby: no command %q\n\n", cmd)
		fmt.Fprintf(errw, usage, config.Path(), store.Dir())
		return 2
	}
	if err != nil {
		fmt.Fprintln(errw, "nearby:", err)
		return 1
	}
	return 0
}

// initCmd writes a commented config for the place named by flags, asking
// for what they leave out.
func initCmd(args []string, in io.Reader, out io.Writer) error {
	p := place.Place{}
	force := false
	var lat, lon string
	for i := 0; i < len(args); i++ {
		a := args[i]
		val := func() string {
			if k, v, ok := strings.Cut(a, "="); ok && strings.HasPrefix(k, "--") {
				return v
			}
			if i+1 < len(args) {
				i++
				return args[i]
			}
			return ""
		}
		switch name, _, _ := strings.Cut(a, "="); name {
		case "--city":
			p.City = val()
		case "--region", "--state":
			p.Region = val()
		case "--lat":
			lat = val()
		case "--lon":
			lon = val()
		case "--tz":
			p.TZ = val()
		case "--force":
			force = true
		default:
			return fmt.Errorf("init: unknown argument %q", a)
		}
	}
	path := config.Path()
	if _, err := os.Stat(path); err == nil && !force {
		return fmt.Errorf("%s already exists (edit it, or nearby init --force to start over)", path)
	}
	r := bufio.NewReader(in)
	ask := func(q string, v *string) error {
		for strings.TrimSpace(*v) == "" {
			fmt.Fprint(out, q)
			line, err := r.ReadString('\n')
			*v = strings.TrimSpace(line)
			if err != nil && *v == "" {
				return fmt.Errorf("init: %s needed (or pass it as a flag; nearby help)", strings.TrimSuffix(strings.TrimSpace(q), ":"))
			}
		}
		return nil
	}
	if err := ask("City: ", &p.City); err != nil {
		return err
	}
	if err := ask("State or region: ", &p.Region); err != nil {
		return err
	}
	if lat == "" || lon == "" {
		fmt.Fprintln(out, "A point in town, in decimal degrees (a map app shows it: long-press a spot).")
	}
	num := func(q string, s *string, lo, hi float64) (float64, error) {
		for {
			if err := ask(q, s); err != nil {
				return 0, err
			}
			f, err := strconv.ParseFloat(strings.TrimSpace(*s), 64)
			if err == nil && f >= lo && f <= hi && f != 0 {
				return f, nil
			}
			fmt.Fprintf(out, "%q isn't a number between %g and %g\n", *s, lo, hi)
			*s = ""
		}
	}
	var err error
	if p.Lat, err = num("Latitude: ", &lat, -90, 90); err != nil {
		return err
	}
	if p.Lon, err = num("Longitude: ", &lon, -180, 180); err != nil {
		return err
	}
	if p.TZ != "" {
		if _, err := time.LoadLocation(p.TZ); err != nil {
			return fmt.Errorf("init: time zone %q: %v", p.TZ, err)
		}
	}
	if err := os.MkdirAll(config.Dir(), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(path, []byte(config.Template(p)), 0o600); err != nil {
		return err
	}
	fmt.Fprintf(out, "wrote %s\nnext: nearby sync, then nearby\n", path)
	return nil
}

func whereCmd(out io.Writer) error {
	cfg, err := config.Load()
	if err == nil && cfg.Place != nil {
		fmt.Fprintf(out, "config: %s (%.4f, %.4f)\n", cfg.Place.City+", "+cfg.Place.Region, cfg.Place.Lat, cfg.Place.Lon)
	} else {
		fmt.Fprintln(out, "config: no place yet (nearby init)")
	}
	fmt.Fprintln(out, "asking ipinfo.io where this internet address is…")
	g, err := place.Guess()
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "guess:  %s, %s (%.4f, %.4f), time zone %s\n", g.City, g.Region, g.Lat, g.Lon, g.TZ)
	fmt.Fprintf(out, "nothing was saved; to use it:\n  nearby init --city %q --region %q --lat %.4f --lon %.4f --tz %q\n", g.City, g.Region, g.Lat, g.Lon, g.TZ)
	return nil
}

func syncCmd(cfg config.Config, errw io.Writer) error {
	w := errw
	if err := os.MkdirAll(store.Dir(), 0o700); err == nil {
		if f, err := os.OpenFile(store.LogPath(), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600); err == nil {
			defer f.Close()
			w = io.MultiWriter(errw, f)
		}
	}
	if err := syncer.Run(cfg, w); err != nil {
		return err
	}
	for h, until := range fetch.Rests(time.Now()) {
		fmt.Fprintf(errw, "resting: %s said no; nearby leaves it alone until %s\n", h, until.Local().Format("Mon 3:04pm"))
	}
	return nil
}

func lsCmd(cfg config.Config, args []string, out io.Writer) error {
	f := ui.Filter{When: ui.Week}
	for _, a := range args {
		switch a {
		case "--today":
			f.When = ui.Today
		case "--tomorrow":
			f.When = ui.Tomorrow
		case "--weekend":
			f.When = ui.Weekend
		case "--month":
			f.When = ui.Month
		case "--all":
			f.When = ui.All
		case "--free":
			f.Free = true
		default:
			if v, ok := strings.CutPrefix(a, "--dates="); ok {
				loc := time.Local
				if cfg.Place != nil {
					loc = cfg.Place.Location()
				}
				from, to, err := ui.ParseDates(v, time.Now(), loc)
				if err != nil {
					return fmt.Errorf("ls: %v", err)
				}
				f.When, f.From, f.To = ui.Range, from, to
				continue
			}
			if strings.HasPrefix(a, "--") {
				return fmt.Errorf("ls: unknown flag %s", a)
			}
			f.Words = append(f.Words, a)
		}
	}
	snap, err := store.LoadSnapshot()
	if err != nil {
		return errors.New("no events yet: run nearby sync")
	}
	loc := snap.Place.Location()
	now := time.Now()
	evs := ui.Apply(snap.Events, f, cfg, now, loc)
	day := ""
	for _, e := range evs {
		t := e.Start
		if t.Before(now) {
			t = now
		}
		if d := ui.DayTitle(t, now, loc); d != day {
			if day != "" {
				fmt.Fprintln(out)
			}
			day = d
			fmt.Fprintln(out, d)
		}
		fmt.Fprintln(out, "  "+ui.Line(e, now, loc))
	}
	if len(evs) == 0 {
		fmt.Fprintln(out, "nothing matches")
	}
	return nil
}

// publishCmd writes the public site from the last snapshot. Only the
// events go out, never the config or where the sync was centred.
func publishCmd(cfg config.Config, args []string, out io.Writer) error {
	pc := config.Publish{}
	if cfg.Publish != nil {
		pc = *cfg.Publish
	}
	for _, a := range args {
		if strings.HasPrefix(a, "-") {
			return fmt.Errorf("publish: unknown flag %s", a)
		}
		pc.Dir = a
	}
	if pc.Dir == "" {
		return fmt.Errorf("publish: say where (nearby publish DIR), or set [publish] dir in %s", config.Path())
	}
	snap, err := store.LoadSnapshot()
	if err != nil {
		return errors.New("publish: no events yet: run nearby sync")
	}
	o := publish.Options{
		Title: or(pc.Title, "Events"), Region: or(pc.Region, "the area"),
		SiteURL: strings.TrimRight(pc.SiteURL, "/"), Contact: pc.Contact,
		From: or(pc.From, "nearby"), FromURL: pc.FromURL, TZ: or(snap.Place.TZ, "UTC"),
	}
	now := time.Now()
	rows := publish.Rows(snap.Events, now)
	if err := publish.Write(pc.Dir, rows, snap.SyncedAt, now, o); err != nil {
		return fmt.Errorf("publish: %v", err)
	}
	fmt.Fprintf(out, "published %d events to %s\n", len(rows), pc.Dir)
	return nil
}

func or(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}
