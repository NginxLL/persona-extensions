package curate

// E2 roster byte-baseline recording test (temporary baseline branch off
// origin/main). It builds one mixed synthetic state covering the RE2-1 sample
// matrix and renders the production HubPageWith roster; the golden is recorded
// from main BEFORE the E2 mechanism change and then byte-compared on the E2
// branch. Fully synthetic English data, offline, zero model calls.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/nwverse/persona-extensions/extensions/enkeep-memory/internal/entry"
	"github.com/nwverse/persona-extensions/extensions/enkeep-memory/internal/memsrc"
	"github.com/nwverse/persona-extensions/extensions/enkeep-memory/internal/store"
)

func e2BaselineParams() memsrc.Params {
	return memsrc.Params{Contribution: "memory", Limit: 200, ResidentBytes: 16384, AsOfDay: "2026-12-06"}
}

func e2BaselineExtras() []memsrc.Extra {
	return []memsrc.Extra{{
		LedgerItems: []entry.ResidentLedgerItem{{
			ID: "e2b-ledger-1", Kind: "rule", Scope: "global", Polarity: "restrict_or_verify",
			Text: "never merge without a green gate", CompactText: "never merge without a green gate",
			Status: "hard", Origin: "user_authored", HardReason: "user_confirmed", EvidenceCount: 3,
		}},
	}}
}

// e2BaselineRosterState builds the mixed population required by RE2-1/M5:
// old explicit global, defaulted-style global (plain global on main), concrete
// project/runtime/object scopes, a legacy empty-scope Workflow without Object,
// active entries across all six facets, >60-day old entries, and a people card.
func e2BaselineRosterState() *store.State {
	mk := func(e *entry.Entry) *entry.Entry { return e }
	es := map[string]*entry.Entry{
		// Old explicit global Interaction Class (pre-E2 data: marker absent).
		"e2b-int-old-global": mk(&entry.Entry{
			ID: "e2b-int-old-global", Facet: entry.Interaction, Grain: entry.Class,
			Text: "report the conclusion first", Status: entry.Stable, Count: 5,
			First: "2026-10-01", Last: "2026-11-02", Tagged: true, Origin: entry.Behavior,
			Scopes:   []entry.Scope{{Kind: entry.ScopeGlobal}},
			Leverage: &entry.Leverage{Reach: entry.ReachCrossProject, Horizon: entry.HorizonLasting},
			Impact:   entry.Impact{Moment: "every_turn", Action: "report the conclusion first"},
		}),
		// Scope-less-style global Action (on E2 this entry carries ScopeDefaulted=true;
		// the wire rendering is identical to this plain global on main).
		"e2b-int-default-global": mk(&entry.Entry{
			ID: "e2b-int-default-global", Facet: entry.Interaction, Grain: entry.Action,
			Text: "always confirm the rollback plan before merging", Status: entry.Stable, Count: 2,
			First: "2026-12-01", Last: "2026-12-01", Tagged: true, Origin: entry.Behavior,
			Scopes: []entry.Scope{{Kind: entry.ScopeGlobal}},
			Impact: entry.Impact{Moment: "every_turn", Action: "confirm the rollback plan before merging"},
		}),
		// Concrete project scope.
		"e2b-int-project": mk(&entry.Entry{
			ID: "e2b-int-project", Facet: entry.Interaction, Grain: entry.Action,
			Text: "run the gate in project-alpha before push", Status: entry.Stable, Count: 3,
			First: "2026-11-10", Last: "2026-11-20", Tagged: true, Origin: entry.Behavior,
			Object: "project-alpha",
			Scopes: []entry.Scope{{Kind: entry.ScopeProject, Name: "project-alpha"}},
			Impact: entry.Impact{Moment: "task_start", Action: "run the gate", Object: "project-alpha"},
		}),
		// Concrete runtime scope.
		"e2b-int-runtime": mk(&entry.Entry{
			ID: "e2b-int-runtime", Facet: entry.Interaction, Grain: entry.Action,
			Text: "use the dsh runtime for dispatched agent tasks", Status: entry.Stable, Count: 2,
			First: "2026-11-12", Last: "2026-11-18", Tagged: true, Origin: entry.Behavior,
			Scopes: []entry.Scope{{Kind: entry.ScopeRuntime, Name: "dsh"}},
			Impact: entry.Impact{Moment: "dispatch", Action: "use the dsh runtime", Object: "dsh"},
		}),
		// Active Judgement.
		"e2b-judg-active": mk(&entry.Entry{
			ID: "e2b-judg-active", Facet: entry.Judgement, Grain: entry.Action,
			Text: "prefer the smaller reversible change", Status: entry.Stable, Count: 2,
			First: "2026-11-20", Last: "2026-11-25", Tagged: true, Origin: entry.Behavior,
			Choice: "pick the smaller reversible change",
			Impact: entry.Impact{Moment: "ask_user", Action: "offer the smaller reversible change"},
		}),
		// Old Judgement (>60 days before the fixed as-of day).
		"e2b-judg-old": mk(&entry.Entry{
			ID: "e2b-judg-old", Facet: entry.Judgement, Grain: entry.Action,
			Text: "old September judgement on review speed", Status: entry.Stable, Count: 1,
			First: "2026-09-01", Last: "2026-09-01", Tagged: true, Origin: entry.Behavior,
			Scopes: []entry.Scope{{Kind: entry.ScopeGlobal}},
		}),
		// Legacy empty-scope Workflow WITHOUT Object (the E2-M3 blind spot).
		"e2b-wf-null-scope-no-object": mk(&entry.Entry{
			ID: "e2b-wf-null-scope-no-object", Facet: entry.Workflow, Grain: entry.Action,
			Text: "the release checklist runs gate then privacy scan", Status: entry.Stable, Count: 4,
			First: "2026-11-20", Last: "2026-11-28", Tagged: true, Origin: entry.Behavior,
			Scopes: nil,
		}),
		// Global Workflow Class with cross-project leverage.
		"e2b-wf-global-class": mk(&entry.Entry{
			ID: "e2b-wf-global-class", Facet: entry.Workflow, Grain: entry.Class,
			Text: "before a release run the full verification", Status: entry.Stable, Count: 6,
			First: "2026-11-25", Last: "2026-12-02", Tagged: true, Origin: entry.Behavior,
			Scopes:   []entry.Scope{{Kind: entry.ScopeGlobal}},
			Leverage: &entry.Leverage{Reach: entry.ReachCrossProject, Horizon: entry.HorizonLasting},
			Impact:   entry.Impact{Moment: "task_start", Action: "run full verification"},
		}),
		// Project-scoped Workflow with Object (export project-block routing).
		"e2b-wf-project": mk(&entry.Entry{
			ID: "e2b-wf-project", Facet: entry.Workflow, Grain: entry.Action,
			Text: "project-beta deploy uses the staging gate", Status: entry.Stable, Count: 3,
			First: "2026-11-15", Last: "2026-11-22", Tagged: true, Origin: entry.Behavior,
			Object: "project-beta",
			Scopes: []entry.Scope{{Kind: entry.ScopeProject, Name: "project-beta"}},
			Impact: entry.Impact{Moment: "task_start", Action: "use the staging gate", Object: "project-beta"},
		}),
		// Old Workflow (>60 days).
		"e2b-wf-old": mk(&entry.Entry{
			ID: "e2b-wf-old", Facet: entry.Workflow, Grain: entry.Action,
			Text: "August release workflow old rule", Status: entry.Stable, Count: 1,
			First: "2026-08-15", Last: "2026-08-15", Tagged: true, Origin: entry.Behavior,
			Scopes: []entry.Scope{{Kind: entry.ScopeGlobal}},
		}),
		// Tools with object scope.
		"e2b-tools-object": mk(&entry.Entry{
			ID: "e2b-tools-object", Facet: entry.Tools, Grain: entry.Action,
			Text: "connect to the build runner through the jump alias", Status: entry.Stable, Count: 3,
			First: "2026-11-25", Last: "2026-11-30", Tagged: true, Origin: entry.Behavior,
			Object: "build-runner",
			Scopes: []entry.Scope{{Kind: entry.ScopeObject, Name: "build-runner"}},
			Impact: entry.Impact{Moment: "use_object", Action: "connect via the jump alias", Object: "build-runner"},
		}),
		// World fact with hardcoded global.
		"e2b-world-fact": mk(&entry.Entry{
			ID: "e2b-world-fact", Facet: entry.World, Grain: entry.Action, Type: "status",
			Text: "the gate runner belongs to the platform team", Status: entry.Stable, Count: 1,
			First: "2026-11-27", Last: "2026-11-29", Tagged: true, Origin: entry.Behavior,
			Subject: "gate-runner", Target: "platform-team",
			Scopes: []entry.Scope{{Kind: entry.ScopeGlobal}},
		}),
		// Active people card.
		"e2b-person-card": mk(&entry.Entry{
			ID: "e2b-person-card", Facet: entry.People, Grain: entry.Action,
			Text: "Alex Park prefers mail summaries", Status: entry.Stable, Count: 1,
			First: "2026-11-26", Last: "2026-11-27", Tagged: true, Origin: entry.Behavior,
			Person: "person:pa", Scopes: []entry.Scope{{Kind: entry.ScopeGlobal}},
		}),
		// Filtered candidate / dormant to pin pool filtering.
		"e2b-persona-cand": mk(&entry.Entry{
			ID: "e2b-persona-cand", Facet: entry.Persona, Grain: entry.Action,
			Text: "synthetic persona candidate", Status: entry.Candidate, Count: 1,
			Last: "2026-11-20", Tagged: true, Origin: entry.Behavior,
		}),
		"e2b-judg-dorm": mk(&entry.Entry{
			ID: "e2b-judg-dorm", Facet: entry.Judgement, Grain: entry.Action,
			Text: "dormant old judgement", Status: entry.Dormant, Count: 1,
			Last: "2026-08-01", Tagged: true, Origin: entry.Behavior,
		}),
	}
	return &store.State{
		Entries: es,
		Contacts: map[string]*entry.Contact{
			"person:pa": {Person: "person:pa", Name: "Alex Park"},
		},
	}
}

func TestE2RosterBaselineGolden(t *testing.T) {
	memsrc.ClearPagePoolCache()
	res, _, err := memsrc.HubPageWith(e2BaselineRosterState(), nil, e2BaselineExtras(), e2BaselineParams())
	if err != nil {
		t.Fatal(err)
	}
	got, err := json.MarshalIndent(res, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')
	goldenPath := filepath.Join("testdata", "e2_roster_baseline.json")
	want, err := os.ReadFile(goldenPath)
	if err != nil {
		t.Fatalf("E2_BASELINE_GOLDEN_BEGIN\n%s\nE2_BASELINE_GOLDEN_END\nmissing golden: %v", got, err)
	}
	if string(want) != string(got) {
		t.Fatalf("E2 roster baseline mismatch:\nE2_BASELINE_GOLDEN_BEGIN\n%s\nE2_BASELINE_GOLDEN_END", got)
	}
}
