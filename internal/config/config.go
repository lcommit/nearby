// Package config is nearby's config file (~/.config/nearby/config.toml,
// or $NEARBY_CONFIG): where you are, how far to look, which sources to
// ask, the lenses (topics) the list can show, and what a published site
// says about itself.
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/lcommit/nearby/internal/place"
)

// Lens is a topic you can narrow the list to, and the words that find it.
type Lens struct {
	Name  string   `toml:"name"`
	Words []string `toml:"words"`
	// Search is what to ask the sites for (the first two Words when empty).
	Search []string `toml:"search,omitempty"`
}

// Config is the whole file.
type Config struct {
	Place *place.Place `toml:"place,omitempty"`
	// Areas are more places to look in besides yours. Each sync asks every
	// source about each, so keep the list short.
	Areas    []place.Place `toml:"area,omitempty"`
	RadiusKm float64       `toml:"radius_km"`
	Days     int           `toml:"days"` // how far ahead to look
	Sources  []string      `toml:"sources"`
	// Local are DoStuff city sites to read too, beyond the one nearby
	// knows for your city, by host name ("do512.com").
	Local []string `toml:"local,omitempty"`
	// PerQuery is how many events one search on a site may page through
	// at most (500 when unset).
	PerQuery int      `toml:"per_query,omitempty"`
	Lenses   []Lens   `toml:"lens"`
	Publish  *Publish `toml:"publish,omitempty"`
}

// Publish is what a published site says about itself (nearby publish).
type Publish struct {
	Dir     string `toml:"dir,omitempty"`      // where to write it, when DIR isn't given
	Title   string `toml:"title,omitempty"`    // "Springfield events"
	Region  string `toml:"region,omitempty"`   // "Springfield"
	SiteURL string `toml:"site_url,omitempty"` // "https://events.example.com"
	Contact string `toml:"contact,omitempty"`  // an email address shown on the page
	From    string `toml:"from,omitempty"`     // who publishes it
	FromURL string `toml:"from_url,omitempty"` // a link for From
}

// AllSources are the sources nearby knows, by the name the config uses.
// Funcheap reads only near San Francisco and Partiful only near San
// Francisco, Los Angeles and New York; elsewhere they skip themselves.
var AllSources = []string{"luma", "meetup", "eventbrite", "allevents", "local", "funcheap", "partiful"}

// Dir is nearby's config folder: $NEARBY_CONFIG's folder when that's
// set, else $XDG_CONFIG_HOME/nearby, else ~/.config/nearby.
func Dir() string { return filepath.Dir(Path()) }

// Path is the config file: $NEARBY_CONFIG, else config.toml in the
// config folder.
func Path() string {
	if p := os.Getenv("NEARBY_CONFIG"); p != "" {
		return p
	}
	d := os.Getenv("XDG_CONFIG_HOME")
	if d == "" {
		h, _ := os.UserHomeDir()
		d = filepath.Join(h, ".config")
	}
	return filepath.Join(d, "nearby", "config.toml")
}

// Default is what's assumed for anything the file leaves out.
func Default() Config {
	return Config{
		RadiusKm: 25,
		Days:     14,
		Sources:  AllSources,
		Lenses:   DefaultLenses(),
	}
}

// DefaultLenses are a few neutral topics.
func DefaultLenses() []Lens {
	return []Lens{
		{Name: "Tech", Words: []string{"tech", "hackathon", "coding", "developer", "startup", "ai", "programming", "maker"}, Search: []string{"tech", "hackathon"}},
		{Name: "Music", Words: []string{"live music", "concert", "open mic", "jam", "dj", "choir", "band"}, Search: []string{"live music", "open mic"}},
		{Name: "Outdoors", Words: []string{"hike", "hiking", "bike", "cycling", "kayak", "climb", "outdoor", "park", "nature", "run club", "walk"}, Search: []string{"hiking", "outdoors"}},
		{Name: "Food", Words: []string{"food", "dinner", "brunch", "tasting", "cooking", "potluck", "market", "coffee"}, Search: []string{"food", "cooking"}},
		{Name: "Arts", Words: []string{"art", "gallery", "museum", "theater", "theatre", "film", "poetry", "dance", "comedy", "improv"}, Search: []string{"art", "theater"}},
		{Name: "Community", Words: []string{"community", "volunteer", "meetup", "social", "book club", "game night", "board games", "language exchange", "newcomers"}, Search: []string{"community", "volunteer"}},
	}
}

// ErrNoConfig is a missing config file.
type ErrNoConfig struct{ Path string }

func (e ErrNoConfig) Error() string {
	return fmt.Sprintf("no config at %s: run `nearby init` first", e.Path)
}

// Load reads the config, the defaults filling in what it leaves out.
func Load() (Config, error) {
	c := Default()
	b, err := os.ReadFile(Path())
	if os.IsNotExist(err) {
		return c, ErrNoConfig{Path()}
	}
	if err != nil {
		return c, err
	}
	var f Config
	md, err := toml.Decode(string(b), &f)
	if err != nil {
		return c, fmt.Errorf("%s: %v", Path(), err)
	}
	if f.RadiusKm <= 0 {
		f.RadiusKm = c.RadiusKm
	}
	if f.Days <= 0 {
		f.Days = c.Days
	}
	if !md.IsDefined("sources") {
		f.Sources = c.Sources
	}
	if !md.IsDefined("lens") {
		f.Lenses = c.Lenses
	}
	for _, s := range f.Sources {
		if !known(s) {
			return f, fmt.Errorf("%s: unknown source %q (known: %s)", Path(), s, strings.Join(AllSources, ", "))
		}
	}
	return f, nil
}

func known(s string) bool {
	for _, k := range AllSources {
		if k == s {
			return true
		}
	}
	return false
}

// Has says whether a source is turned on.
func (c Config) Has(src string) bool {
	for _, s := range c.Sources {
		if s == src {
			return true
		}
	}
	return false
}

// Template is a commented config for one place, what `nearby init` writes.
func Template(p place.Place) string {
	q := func(s string) string { return fmt.Sprintf("%q", s) }
	tz := p.TZ
	tzLine := fmt.Sprintf("tz = %s", q(tz))
	if tz == "" {
		tzLine = "# tz = \"America/Chicago\"   # your time zone (default: this computer's)"
	}
	return `# nearby: events near you, now and soon.
# Edit freely; ` + "`nearby help`" + ` explains the commands.

# Where you are. nearby never guesses this on its own (` + "`nearby where`" + `
# can suggest it from your internet address, only when you ask).
[place]
city = ` + q(p.City) + `
region = ` + q(p.Region) + `   # state or region, e.g. "Texas"
lat = ` + fmt.Sprint(p.Lat) + `
lon = ` + fmt.Sprint(p.Lon) + `
` + tzLine + `

# How far around you (km) and how many days ahead to look.
radius_km = 25
days = 14

# The sites to read. Funcheap only reads near San Francisco, and Partiful
# only near San Francisco, Los Angeles and New York; elsewhere they skip
# themselves. Remove any you don't want.
sources = ["luma", "meetup", "eventbrite", "allevents", "local", "funcheap", "partiful"]

# More DoStuff city sites to read ("do512.com"); yours is found by itself.
# local = ["do512.com"]

# More towns to look in besides yours (each one is more requests per sync).
# [[area]]
# city = "Another Town"
# region = "Texas"
# lat = 30.0
# lon = -97.0

# Lenses are topics you can narrow the list to (l in the app). Words match
# an event's title, host and tags; phrases (with a space) its description
# too. The first two words (or search) are also asked of the sites.
# Leave them out to get the defaults: Tech, Music, Outdoors, Food, Arts,
# Community.
# [[lens]]
# name = "Running"
# words = ["run club", "5k", "running"]
# search = ["run club"]

# What a published site says about itself (nearby publish DIR).
# [publish]
# title = "Springfield events"
# region = "Springfield"
# site_url = "https://events.example.com"
# contact = "events@example.com"
# from = "Your Name"
# from_url = "https://example.com"
`
}

// Matches says which lenses an event falls under: any of a lens's words
// in name, or one of its phrases (words with a space) in about.
func (c Config) Matches(name, about string) []string {
	words := func(text string) string {
		return " " + strings.Join(strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
			return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '&' || r == '\'')
		}), " ") + " "
	}
	n, a := words(name), words(about)
	var out []string
	for _, l := range c.Lenses {
		for _, w := range l.Words {
			w = strings.ToLower(w)
			phrase := strings.Contains(strings.TrimSpace(w), " ")
			if !strings.HasPrefix(w, " ") {
				w = " " + w
			}
			if !strings.HasSuffix(w, " ") && len(strings.TrimSpace(w)) <= 4 {
				w += " " // short words whole: "art" isn't "party"
			}
			if strings.Contains(n, w) || phrase && strings.Contains(a, w) {
				out = append(out, l.Name)
				break
			}
		}
	}
	return out
}

// SearchTerms are the words to ask the sites for, across all lenses.
func (c Config) SearchTerms() []string {
	seen := map[string]bool{}
	var out []string
	for _, l := range c.Lenses {
		s := l.Search
		if len(s) == 0 {
			s = l.Words
			if len(s) > 2 {
				s = s[:2]
			}
		}
		for _, w := range s {
			w = strings.TrimSpace(strings.ToLower(w))
			if w != "" && !seen[w] {
				seen[w] = true
				out = append(out, w)
			}
		}
	}
	return out
}
