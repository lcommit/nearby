package place

import "testing"

func TestAreas(t *testing.T) {
	here := Place{City: "Chicago", State: "IL", Country: "US", TZ: "America/Chicago"}
	got := Areas(here, []Place{{City: "Evanston", Region: "Illinois"}, {City: "chicago", Region: "IL"}, {City: "Oak Park"}})
	if len(got) != 3 || got[1].City != "Evanston" || got[2].City != "Oak Park" {
		t.Fatalf("areas: %v", got)
	}
	if got[1].State != "IL" || got[2].State != "IL" || got[2].TZ != here.TZ {
		t.Fatalf("not filled in: %+v", got[2])
	}
}

func TestResolveNeedsAPlace(t *testing.T) {
	if _, err := Resolve(nil); err != ErrNoPlace {
		t.Fatalf("no place: %v", err)
	}
	if _, err := Resolve(&Place{City: "Chicago"}); err != ErrNoPlace {
		t.Fatalf("a city without a point: %v", err)
	}
	p, err := Resolve(&Place{City: "Chicago", Region: "Illinois", Lat: 41.8837, Lon: -87.6319})
	if err != nil || p.State != "IL" || p.Country != "US" || p.From != "config" {
		t.Fatalf("%+v %v", p, err)
	}
}
