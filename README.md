# nearby

Events near you, now and soon, in your terminal.

`nearby` reads the public event listings for your town from a handful of
sites (Luma, Meetup, Eventbrite, AllEvents, your city's DoStuff site,
Funcheap in the San Francisco Bay Area, Partiful in San Francisco, Los
Angeles and New York), folds an event posted on more than one site into
one entry, sets aside the listings that are mostly ads, and shows what's
coming up, grouped by day. It can also publish the list as a small static
website.

It runs on your own computer, for any city. Nothing is sent anywhere but
the requests to the event sites themselves (and, for events listed with
only an address, a lookup on OpenStreetMap's geocoder).

From Late Commit.

## Install

With Go 1.26 or newer:

```sh
go install github.com/lcommit/nearby@latest
```

## Set up your town

```sh
nearby init
```

It asks for your city, state or region, and a point in town (latitude and
longitude in decimal degrees: in most map apps, long-press a spot). You
can pass them as flags instead:

```sh
nearby init --city Springfield --region Illinois --lat 39.7984 --lon -89.6544 --tz America/Chicago
```

That writes `~/.config/nearby/config.toml`, with comments. nearby never
works out where you are on its own. If you'd like a suggestion,
`nearby where` asks ipinfo.io about your internet address (only when you
run it) and prints an `init` line you can use. See
[config.example.toml](config.example.toml) for everything you can set:
the radius, how many days ahead, which sites, more towns, and lenses
(topics like Tech, Music, Outdoors, Food, Arts, Community).

## Find events

```sh
nearby sync     # read the sites: a minute or two
nearby          # the list
```

In the list:

| Key | What it does |
|---|---|
| `j` `k` `↑` `↓` | move |
| `enter` | the event's details: time, place, host, price, description, every page that listed it |
| `o` | open the event's page in your browser |
| `/` | search; `esc` clears it |
| `x` | dismiss the event: out of your list (kept on your computer only, forgotten after the event) |
| `u` | undo the last dismiss |
| `X` | show dismissed events again (✕); `x` on one brings it back |
| `t` | when: any time, today, tomorrow, this weekend, the next 7 or 30 days, or days you type (`dec 20`, `dec 20 - 27`, `12/20 to 1/3`) |
| `l` | lens: every topic, or one of yours |
| `f` | free events only |
| `p` | show promotional listings too (hidden by default) |
| `s` | sync in the background |
| `esc` | back |
| `?` | help |
| `q` | quit |

Or as text: `nearby ls`, `nearby ls --today`, `nearby ls --dates="dec 20 - 27"`, `nearby ls --weekend --free
board games`.

Your events and nearby's notes about each site live in
`~/.local/share/nearby`. `NEARBY_CONFIG` and `NEARBY_DATA` point it
elsewhere.

## Publish your own site

```sh
nearby publish ./site
```

writes a static site from the last sync: a page you can search and filter,
the events as CSV, JSON and an `.ics` calendar, an Atom feed of new finds,
a README on using the data, and an About & privacy page. Put the folder
on any static host. Set its title, region, address, contact and byline in
the `[publish]` section of your config.

For example, [events.latecommit.com](https://events.latecommit.com) is
published this way, "From Late Commit".

Only the events go out: never your config, where your syncs are centred,
or anything else from your computer. **Private gatherings are never
published**: a Partiful event is listed only at a named venue, never at a
street address or a home, and house parties stay off even when the same
event is posted elsewhere too.

## Being a good citizen

nearby reads other people's websites, so it tries hard to be a light,
polite visitor:

- **One request at a time per site**, with a pause between (1.5 s; 5 s for
  Eventbrite), and an honest User-Agent that names nearby and links here.
- **Refusals are remembered.** When a site says no (403, 429, 503, or a
  challenge page), nearby stops asking it, honours `Retry-After`, and keeps
  the refusal on disk so the next sync leaves the site alone too. Each
  refusal in a row doubles the rest, up to two days. A refusal is never
  answered by asking again some other way.
- **Daily caps.** Each site gets at most 400 requests a day (60 for the
  touchiest), whatever happens.
- **Less of the touchy sites.** Eventbrite is read at most once a day,
  only around your own town, a few pages deep. Most syncs read only today
  and tomorrow in full; the rest of the window is re-read every few hours.
- **Back off on failure.** A site that sends nothing back is retried after
  25 minutes, doubling up to 6 hours.
- **Geocoding within OpenStreetMap's policy**: at most one lookup a second,
  a capped number per sync, every answer cached for good, and only the
  event's own address sent.
- Sites outside their region (Funcheap, Partiful) are not asked at all.

Please don't run syncs in a tight loop: once an hour is plenty.

## Each site's terms

The events belong to the sites and the people who posted them. Each site
has its own terms of use, and you are responsible for how you use them
and the data you get from them. Sign up, buy tickets and check the details
on the event's own page.

## Building and testing

```sh
go build ./...
go vet ./...
go test ./...
```

The tests use saved, trimmed copies of the sites' pages and temporary
folders; they never touch the network or your own config and data.

## License

MIT. The fonts bundled with the published site are under the SIL Open
Font License (see `internal/publish/site/fonts/OFL.txt`).
