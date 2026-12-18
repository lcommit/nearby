package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/lcommit/nearby/internal/place"
)

func TestTemplateRoundTrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.toml")
	t.Setenv("NEARBY_CONFIG", p)
	if _, err := Load(); err == nil {
		t.Fatal("no file should be an error")
	}
	here := place.Place{City: "Springfield", Region: "Illinois", Lat: 39.8017, Lon: -89.6436, TZ: "America/Chicago"}
	if err := os.WriteFile(p, []byte(Template(here)), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.Place == nil || c.Place.City != "Springfield" || c.Place.Lat != 39.8017 || c.Place.TZ != "America/Chicago" {
		t.Fatalf("%+v", c.Place)
	}
	if len(c.Sources) != len(AllSources) || len(c.Lenses) != 6 || c.Days != 14 || c.RadiusKm != 25 {
		t.Fatalf("%+v", c)
	}
}

func TestUnknownSource(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.toml")
	t.Setenv("NEARBY_CONFIG", p)
	os.WriteFile(p, []byte("sources = [\"luma\", \"myspace\"]\n"), 0o600)
	if _, err := Load(); err == nil {
		t.Fatal("an unknown source should be an error")
	}
}

func TestMatches(t *testing.T) {
	c := Default()
	if got := c.Matches("open mic night", ""); len(got) != 1 || got[0] != "Music" {
		t.Fatalf("%v", got)
	}
	if got := c.Matches("birthday party", ""); len(got) != 0 {
		t.Fatalf("\"art\" matched inside \"party\": %v", got)
	}
}
