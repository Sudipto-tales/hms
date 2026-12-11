package modules

import (
	"maps"
	"slices"
	"strings"
	"testing"
)

func TestCatalogue(t *testing.T) {
	if len(byKey) != len(Catalogue) {
		t.Error("a key is used twice")
	}
	// A module may need only modules listed before it, so nothing can need itself in a circle.
	seen := set{}
	for _, m := range Catalogue {
		for _, n := range m.Needs {
			if !seen[n] && n != "patients" { // billing is core, so it comes before patients
				t.Errorf("%s needs %s, which isn't listed before it", m.Key, n)
			}
		}
		for category, o := range m.Offers {
			if o == "" || m.Core && o != Included {
				t.Errorf("%s for %s: %q", m.Key, category, o)
			}
		}
		seen[m.Key] = true
	}
	for _, m := range Catalogue {
		var walk func(key string, path []string)
		walk = func(key string, path []string) {
			if slices.Contains(path, key) {
				t.Fatalf("circle: %v", append(path, key))
			}
			for _, n := range byKey[key].Needs {
				walk(n, append(slices.Clone(path), key))
			}
		}
		walk(m.Key, nil)
	}
}

func TestStatuses(t *testing.T) {
	plan := strings.Fields("patients doctors appointments lab inventory dispense")
	for name, c := range map[string]struct {
		overrides  map[string]bool
		pauses     []string
		on, paused string
		off        string
	}{
		"plain":                   {on: "core staff billing patients doctors appointments lab inventory dispense", off: "radiology ipd nonsense"},
		"extra":                   {overrides: map[string]bool{"radiology": true}, on: "radiology"},
		"removed":                 {overrides: map[string]bool{"lab": false}, off: "lab", on: "patients"},
		"core can't be removed":   {overrides: map[string]bool{"core": false, "staff": false}, on: "core staff"},
		"unknown key":             {overrides: map[string]bool{"nonsense": true}, off: "nonsense", on: "lab"},
		"needs something missing": {overrides: map[string]bool{"counters": true, "inventory": false}, off: "inventory dispense counters", on: "lab"},
		"paused":                  {pauses: []string{"lab"}, paused: "lab", on: "patients doctors"},
		"dependents pause too":    {pauses: []string{"patients"}, paused: "patients appointments lab billing", on: "doctors dispense core"},
		"two steps away":          {pauses: []string{"staff"}, paused: "staff doctors appointments", on: "patients lab"},
		"core never pauses":       {pauses: []string{"core"}, on: "core staff lab"},
		"paused but not bought":   {pauses: []string{"radiology"}, off: "radiology"},
	} {
		got := statuses(plan, c.overrides, c.pauses, "hospital")
		for want, keys := range map[Status]string{On: c.on, Paused: c.paused, "": c.off} {
			for _, key := range strings.Fields(keys) {
				if got[key] != want {
					t.Errorf("%s: %s is %q, want %q", name, key, got[key], want)
				}
			}
		}
	}
	// A medical shop has no patients, and bills all the same.
	if got := statuses([]string{"inventory"}, nil, nil, "shop"); got["billing"] != On {
		t.Error(got)
	}
	if got := slices.Sorted(maps.Keys(statuses(nil, nil, nil, "hospital"))); !slices.Equal(got, strings.Fields("assistant channels core staff")) {
		t.Error("without a plan:", got)
	}
}
