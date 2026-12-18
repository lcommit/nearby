package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lcommit/nearby/internal/event"
	"github.com/lcommit/nearby/internal/place"
	"github.com/lcommit/nearby/internal/store"
)

func sandbox(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local", "share"))
	t.Setenv("NEARBY_CONFIG", filepath.Join(home, "config.toml"))
	t.Setenv("NEARBY_DATA", filepath.Join(home, "data"))
	return home
}

func runIt(t *testing.T, in string, args ...string) (string, string, int) {
	var out, errw bytes.Buffer
	code := run(args, strings.NewReader(in), &out, &errw)
	return out.String(), errw.String(), code
}

func TestHelpAndUnknown(t *testing.T) {
	sandbox(t)
	if out, _, code := runIt(t, "", "help"); code != 0 || !strings.Contains(out, "nearby init") {
		t.Fatalf("%d %s", code, out)
	}
	if _, _, code := runIt(t, "", "frobnicate"); code != 2 {
		t.Fatalf("unknown command: %d", code)
	}
	if _, errw, code := runIt(t, "", "ls"); code != 1 || !strings.Contains(errw, "nearby init") {
		t.Fatalf("no config: %d %s", code, errw)
	}
}

func TestInitAsksAndWrites(t *testing.T) {
	home := sandbox(t)
	out, errw, code := runIt(t, "Springfield\nIllinois\nabc\n39.7984\n-89.6544\n", "init", "--tz", "America/Chicago")
	if code != 0 {
		t.Fatalf("%d %s %s", code, out, errw)
	}
	b, _ := os.ReadFile(filepath.Join(home, "config.toml"))
	for _, want := range []string{`city = "Springfield"`, "lat = 39.7984", "lon = -89.6544", `tz = "America/Chicago"`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("config lacks %s:\n%s", want, b)
		}
	}
	if _, _, code := runIt(t, "", "init", "--city", "X", "--region", "Y", "--lat", "1", "--lon", "1"); code == 0 {
		t.Fatal("init over an existing config should refuse without --force")
	}
}

func TestLsAndPublish(t *testing.T) {
	home := sandbox(t)
	if _, errw, code := runIt(t, "", "init", "--city=Springfield", "--region=Illinois", "--lat=39.7984", "--lon=-89.6544", "--tz=America/Chicago"); code != 0 {
		t.Fatal(errw)
	}
	soon := time.Now().Add(3 * time.Hour)
	store.SaveSnapshot(&store.Snapshot{Place: place.Place{City: "Springfield", TZ: "America/Chicago", Lat: 39.7984, Lon: -89.6544}, SyncedAt: time.Now(),
		Events: []*event.Event{
			{ID: "luma:1", Source: "luma", Title: "Board Game Night", Start: soon, URL: "https://example.com/1", Venue: "Public Library"},
			{ID: "partiful:2", Source: "partiful", Title: "House Party", Start: soon, URL: "https://example.com/2", Venue: "12 Oak St"},
		}})
	out, errw, code := runIt(t, "", "ls", "board")
	if code != 0 || !strings.Contains(out, "Board Game Night") || strings.Contains(out, "House Party") {
		t.Fatalf("%d %s %s", code, out, errw)
	}
	site := filepath.Join(home, "site")
	if out, errw, code := runIt(t, "", "publish", site); code != 0 || !strings.Contains(out, "published 1 events") {
		t.Fatalf("%d %s %s", code, out, errw)
	}
	js, _ := os.ReadFile(filepath.Join(site, "events.json"))
	if strings.Contains(string(js), "House Party") || strings.Contains(string(js), "39.7984") {
		t.Fatal("a private gathering or the sync's place went out")
	}
}
