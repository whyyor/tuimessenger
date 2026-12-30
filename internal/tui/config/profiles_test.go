package config

import (
	"slices"
	"strings"
	"testing"
)

// A table-driven test: each case is one tuimessenger.yaml and what parsing it should give.
func TestParseProfiles(t *testing.T) {
	cases := []struct {
		name     string
		yaml     string
		profiles []string // profile names expected, in file order
		problem  string   // a piece of the one warning expected; "" means none
	}{
		{
			name: "valid, file order kept",
			yaml: `profiles:
  work: {networks: [slack]}
  personal:
    networks: [whatsapp, signal]
`,
			profiles: []string{"work", "personal"},
		},
		{
			name: "typo in a network: warned on its line, the rest kept",
			yaml: `profiles:
  work: {networks: [slack, whatsap]}
`,
			profiles: []string{"work"},
			problem:  `line 2: unknown network "whatsap" (did you mean "whatsapp"?)`,
		},
		{
			name: "all is built in",
			yaml: `profiles:
  all: {networks: [slack]}
  work: {networks: [slack]}
`,
			profiles: []string{"work"},
			problem:  `line 2: "all" is built in`,
		},
		{
			name: "a name used twice keeps the first",
			yaml: `profiles:
  work: {networks: [slack]}
  work: {networks: [whatsapp]}
`,
			profiles: []string{"work"},
			problem:  `line 3: profile "work" is defined twice`,
		},
		{
			name: "networks must be a list",
			yaml: `profiles:
  work: {networks: slack}
`,
			problem: "should be a list",
		},
		{
			name: "no valid network: dropped",
			yaml: `profiles:
  work: {networks: [nope]}
`,
			problem: "has no networks",
		},
		{
			name: "unknown setting in a profile",
			yaml: `profiles:
  work: {networks: [slack], mute: true}
`,
			profiles: []string{"work"},
			problem:  `unknown profile setting "mute"`,
		},
		{
			name: "mute_others must be true or false; the profile still counts",
			yaml: `profiles:
  work: {networks: [slack], mute_others: please}
`,
			profiles: []string{"work"},
			problem:  "line 2: profiles.work.mute_others should be true or false",
		},
		{
			name: "a typo of mute_others is suggested",
			yaml: `profiles:
  work: {networks: [slack], mute_other: true}
`,
			profiles: []string{"work"},
			problem:  `unknown profile setting "mute_other" (did you mean "mute_others"?)`,
		},
		{
			name: "a profile must be key: value pairs",
			yaml: `profiles:
  work: [slack]
`,
			problem: "profiles.work should be a list of key: value",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) { // each case shows up by name in the test output
			uf, problems := ParseUserFile([]byte(tc.yaml), t.TempDir())

			var names []string
			for _, p := range uf.Profiles {
				names = append(names, p.Name)
			}
			if !slices.Equal(names, tc.profiles) {
				t.Errorf("profiles %v, want %v", names, tc.profiles)
			}

			if tc.problem == "" {
				if len(problems) > 0 {
					t.Errorf("unexpected problems: %v", problems)
				}
			} else if !slices.ContainsFunc(problems, func(p string) bool { return strings.Contains(p, tc.problem) }) {
				t.Errorf("no problem containing %q in %v", tc.problem, problems)
			}
		})
	}
}

// A profile's networks keep their order and lose duplicates; FindProfile finds them by name.
func TestProfileNetworksAndFind(t *testing.T) {
	uf, problems := ParseUserFile([]byte("profiles:\n  work: {networks: [slack, whatsapp, slack]}\n"), t.TempDir())
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	cfg := &Config{Profiles: uf.Profiles}
	work := cfg.FindProfile("work")
	if work == nil || !slices.Equal(work.Networks, []string{"slack", "whatsapp"}) {
		t.Errorf("work: %+v", work)
	}
	if cfg.FindProfile("play") != nil {
		t.Error("a profile that isn't defined should be nil")
	}
}

// mute_others is read in any order next to networks, and is off unless set.
func TestParseMuteOthers(t *testing.T) {
	uf, problems := ParseUserFile([]byte("profiles:\n  work: {mute_others: true, networks: [slack]}\n  play: {networks: [whatsapp]}\n"), t.TempDir())
	if len(problems) > 0 || len(uf.Profiles) != 2 {
		t.Fatalf("%+v %v", uf.Profiles, problems)
	}
	if !uf.Profiles[0].MuteOthers || uf.Profiles[1].MuteOthers {
		t.Errorf("work mutes, play doesn't: %+v", uf.Profiles)
	}
}
