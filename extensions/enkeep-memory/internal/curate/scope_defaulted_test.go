package curate

import (
	"testing"

	"github.com/nwverse/persona-extensions/extensions/enkeep-memory/internal/entry"
)

func TestScopeDefaultedAtBirth(t *testing.T) {
	cases := []struct {
		name      string
		promptVer string
		scope     string
		want      bool
	}{
		{"empty scope on daily/21 defaults", "daily/21", "", true},
		{"blank scope on daily/21 defaults", "daily/21", "   ", true},
		{"always is a time word", "daily/21", "always", true},
		{"Always canonicalizes", "daily/21", "Always", true},
		{"lasting time word", "daily/21", "lasting", true},
		{"chinese time word 以后", "daily/21", "以后", true},
		{"chinese time word 每次", "daily/21", "每次", true},
		{"explicit global token is not defaulted", "daily/21", "global", false},
		{"chinese explicit global", "daily/21", "全局", false},
		{"all is an explicit cross-place quantifier", "daily/21", "all", false},
		{"concrete project scope is not defaulted", "daily/21", "project-x", false},
		{"runtime scope is not defaulted", "daily/21", "dsh", false},
		{"daily/20 empty scope never sets marker", "daily/20", "", false},
		{"daily/20 always never sets marker", "daily/20", "always", false},
		{"future prompt version counts as >= 21", "daily/99", "", true},
		{"malformed prompt version never sets marker", "daily/unknown", "", false},
		{"empty prompt never sets marker", "", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := scopeDefaultedAtBirth(tc.promptVer, tc.scope); got != tc.want {
				t.Fatalf("scopeDefaultedAtBirth(%q,%q) = %v, want %v", tc.promptVer, tc.scope, got, tc.want)
			}
		})
	}
}

func TestScopeDefaultedTimeWordsAreGenericOnly(t *testing.T) {
	// The table must stay a small generic time/frequency set: every word must
	// canonicalize to itself and must not be a place or explicit-global token.
	for _, w := range scopeDefaultedTimeWords {
		if w == "" {
			t.Fatal("empty time word in table")
		}
	}
	// Explicit place/global words must NOT be in the time table.
	for _, bad := range []string{"global", "全局", "all", "所有", "project-x", "life", "synth-ws"} {
		for _, w := range scopeDefaultedTimeWords {
			if w == bad {
				t.Fatalf("%q must not be classified as a generic time word", bad)
			}
		}
	}
}

func TestResolveScopeDefaulted(t *testing.T) {
	g := []entry.Scope{{Kind: entry.ScopeGlobal}}
	proj := []entry.Scope{{Kind: entry.ScopeProject, Name: "project-x"}}
	gAndProj := []entry.Scope{{Kind: entry.ScopeGlobal}, {Kind: entry.ScopeProject, Name: "project-x"}}

	cases := []struct {
		name    string
		merged  []entry.Scope
		parties []ScopeParty
		want    bool
	}{
		{"global from a defaulted party only", g, []ScopeParty{
			{Scopes: g, Defaulted: true},
		}, true},
		{"global from an explicit global party", g, []ScopeParty{
			{Scopes: g, Defaulted: false},
		}, false},
		{"pre-E2 entry (marker absent) is explicit", g, []ScopeParty{
			{Scopes: g, Defaulted: false},
		}, false},
		{"defaulted global merged with concrete project party", gAndProj, []ScopeParty{
			{Scopes: g, Defaulted: true},
			{Scopes: proj, Defaulted: false}, // project party is not a global contributor
		}, true},
		{"explicit global among contributors flips to false", gAndProj, []ScopeParty{
			{Scopes: g, Defaulted: true},
			{Scopes: g, Defaulted: false},
		}, false},
		{"no global in union is false even with defaulted parties", proj, []ScopeParty{
			{Scopes: proj, Defaulted: true},
		}, false},
		{"no parties and global merged is false", g, nil, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := resolveScopeDefaulted(tc.merged, tc.parties...); got != tc.want {
				t.Fatalf("resolveScopeDefaulted = %v, want %v", got, tc.want)
			}
		})
	}
}
