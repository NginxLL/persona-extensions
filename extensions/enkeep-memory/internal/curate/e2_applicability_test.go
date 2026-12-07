package curate

// E2 (applicability redesign, package E2 "extraction carries provenance") tests.
//
// Every fixture here is fully synthetic and de-identified: English invented
// sentences, "synth-" ids and placeholder names. The tests are offline and make
// zero model calls; they pin:
//
//   - scopesOf: an unstated scope is the new "not stated" value (empty list),
//     never a default global; explicit global and the Tools-object anchor keep
//     their mappings;
//   - unitProvenance is the single source shared by the model input and the
//     evidence stamping (the four values are literally equal);
//   - digestRequest serializes the provenance block into the daily request and
//     the contract version is daily/21;
//   - the current per-turn roster selection is byte-equivalent for the old
//     persisted shape (explicit global scope) and the new empty representation;
//   - checkObservation accepts a scope-less observation and keeps no scope.

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/nwverse/persona-extensions/extensions/enkeep-memory/internal/entry"
	"github.com/nwverse/persona-extensions/extensions/enkeep-memory/internal/kbsrc"
	"github.com/nwverse/persona-extensions/extensions/enkeep-memory/internal/memsrc"
	"github.com/nwverse/persona-extensions/extensions/enkeep-memory/internal/norm"
	"github.com/nwverse/persona-extensions/extensions/enkeep-memory/internal/prompts"
	"github.com/nwverse/persona-extensions/extensions/enkeep-memory/internal/schema"
	"github.com/nwverse/persona-extensions/extensions/enkeep-memory/internal/store"
	"github.com/nwverse/persona-extensions/extensions/enkeep-memory/internal/triage"
	"github.com/nwverse/persona-extensions/extensions/enkeep-memory/internal/verify"
)

// e2Line builds one synthetic line the way production parsers represent it.
func e2Line(n int, body string) norm.Line {
	return norm.Line{N: n, Speaker: norm.Me, Body: body}
}

// e2ProvenanceUnit is the tag-rich synthetic direct-human chat used by the
// request-wiring and same-source tests.
func e2ProvenanceUnit() (*Unit, triage.Decision) {
	u := &Unit{
		Ref:    "chats/synth-e2-chat",
		Entity: "chats",
		Day:    "2026-12-06",
		Meta: kbsrc.Meta{ID: "synth-e2-chat", Kind: "dm", Name: "Synth E2 DM", Space: "synth-space",
			Tags: []string{"workspace:synth-ws", "session_class:direct_human"}, People: []string{"synth-member"}},
		Lines: []norm.Line{e2Line(1, "synthetic line about the rollback rule")},
		Who:   map[int]string{1: entry.WhoSelf},
	}
	d := triage.Decision{Chat: u.Ref, Shown: map[int]bool{1: true}, Tier: triage.TierOwn}
	return u, d
}

// TestE2ScopesOfUnstatedIsEmpty pins the E2 birth-default change.
func TestE2ScopesOfUnstatedIsEmpty(t *testing.T) {
	known := &known{byName: map[string][]string{"synth-project-alpha": []string{"projects/synth-proj-a"}}}
	cases := []struct {
		name   string
		f      entry.Facet
		scope  string
		object string
		k      *known
		want   []entry.Scope
	}{
		{"empty interaction is not global", entry.Interaction, "", "", nil, nil},
		{"blank scope is not global", entry.Judgement, "   ", "", nil, nil},
		{"empty workflow stays empty even with an object", entry.Workflow, "", "synth-object", nil, nil},
		{"empty tools scope anchors the required object", entry.Tools, "", "synth-machine", nil,
			[]entry.Scope{{Kind: entry.ScopeObject, Name: "synth-machine"}}},
		{"empty tools scope without object is empty", entry.Tools, "", "", nil, nil},
		{"explicit global stays global", entry.Interaction, "global", "", nil,
			[]entry.Scope{{Kind: entry.ScopeGlobal}}},
		{"chinese global token stays global", entry.Interaction, "全局", "", nil,
			[]entry.Scope{{Kind: entry.ScopeGlobal}}},
		{"explicit global on tools with object keeps global mapping", entry.Tools, "global", "synth-machine", nil,
			[]entry.Scope{{Kind: entry.ScopeGlobal}}},
		{"runtime name maps to runtime", entry.Interaction, "dsh", "", &known{},
			[]entry.Scope{{Kind: entry.ScopeRuntime, Name: "dsh"}}},
		{"known project name maps to project", entry.Interaction, "synth-project-alpha", "", known,
			[]entry.Scope{{Kind: entry.ScopeProject, Name: "synth-project-alpha"}}},
		{"unknown named scope defaults to project", entry.Interaction, "synth-new-project", "", nil,
			[]entry.Scope{{Kind: entry.ScopeProject, Name: "synth-new-project"}}},
	}
	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			if got := scopesOf(tc.f, tc.scope, tc.object, tc.k); !reflect.DeepEqual(got, tc.want) {
				// nil and an empty non-nil slice are the same "no scope" value here.
				if len(got) == 0 && len(tc.want) == 0 {
					continue
				}
				t.Fatalf("scopesOf(%s,%q,%q) = %#v, want %#v", tc.f, tc.scope, tc.object, got, tc.want)
			}
		})
	}
}

// TestE2UnitProvenanceMatchesEvidenceStamping verifies the model input and the
// evidence rows are stamped from one shared projection with identical values.
func TestE2UnitProvenanceMatchesEvidenceStamping(t *testing.T) {
	u, _ := e2ProvenanceUnit()
	st := &store.State{}
	c := &Curator{St: &store.Store{S: st}}
	prov := unitProvenance(u, st)
	wantProv := schema.Provenance{
		System:       entry.SrcChat, // chats/<id> without an internal prefix -> S8
		Space:        "synth-space",
		Workspace:    "synth-ws",
		SessionClass: string(entry.SessionDirectHuman),
	}
	if prov != wantProv {
		t.Fatalf("unitProvenance = %+v, want %+v", prov, wantProv)
	}

	ev := []obsEvidence{{
		Evidence: store.Evidence{
			N: 1, Speaker: "我", Who: entry.WhoSelf, Quote: "synthetic line about the rollback rule",
		},
		who: entry.WhoSelf,
	}}
	got := c.entryEvidenceWith(u, nil, nil, false, ev, nil)
	if len(got) != 1 {
		t.Fatalf("evidence rows = %d, want 1", len(got))
	}
	x := got[0].Evidence
	if x.Source != prov.System || x.Space != prov.Workspace != prov.Workspace ||
		string(x.SessionClass) != prov.SessionClass {
		t.Fatalf("evidence provenance %q/%q/%q/%q does not match input provenance %+v",
			x.Source, x.Space, x.Workspace, x.SessionClass, prov)
	}

	// Agent-session fallback: workspace comes from the registered session's project
	// directory basename and the session class from the seen-session record.
	au := &Unit{
		Ref:    "agents/synth-agent-1",
		Entity: "agents",
		Day:    "2026-12-06",
		Meta:   kbsrc.Meta{ID: "synth-agent-1", Kind: "agent", Name: "Synth Coding Agent"},
		Lines:  []norm.Line{e2Line(1, "synthetic task line")},
		Who:    map[int]string{1: entry.WhoSelf},
	}
	st2 := &store.State{SeenSessions: map[string]*store.SeenSession{
		"synth-agent-1": {Project: "/synthetic-root/projects/synth-proj-beta", SessionClass: entry.SessionCodingAgent},
	}}
	ap := unitProvenance(au, st2)
	if ap.System != entry.SrcAgent || ap.Workspace != "synth-proj-beta" ||
		string(ap.SessionClass) != string(entry.SessionCodingAgent) || ap.Space != "" {
		t.Fatalf("agent provenance = %+v, want S3 / synth-proj-beta / coding_agent / empty space", ap)
	}
}

// TestE2DigestRequestCarriesProvenance drives the real request builder and
// decodes the JSON the model would receive.
func TestE2DigestRequestCarriesProvenance(t *testing.T) {
	c, _ := newCurator(t, nil, "shadow")
	u, d := e2ProvenanceUnit()
	owner := []string{"Synth Owner"}
	b := c.builder(u.Day, owner)
	req, key := c.digestRequest(b, u, d, owner, nil)
	if key == "" {
		t.Fatal("digestRequest returned an empty ledger key")
	}
	if req.System != prompts.Daily {
		t.Fatal("request system prompt is not the embedded daily prompt")
	}
	if schema.DailyPrompt != "daily/21" {
		t.Fatalf("DailyPrompt = %q, want daily/21 (bump the version with the prompt edit)", schema.DailyPrompt)
	}
	var in schema.DailyInput
	if err := json.Unmarshal([]byte(req.User), &in); err == nil {
		// Plain DailyInput JSON on this fixture (no ledger digest, not a recording).
		if in.Provenance == nil {
			t.Fatalf("request JSON has no provenance block: %s", req.User)
		}
		want := &schema.Provenance{
			System:       entry.SrcChat,
			Space:        "synth-space",
			Workspace:    "synth-ws",
			SessionClass: string(entry.SessionDirectHuman),
		}
		if !reflect.DeepEqual(in.Provenance, want) {
			t.Fatalf("request provenance = %+v, want %+v", in.Provenance, want)
		}
	} else {
		// Wrapper cases (ledger digest / lexicon) embed DailyInput; decode the
		// promoted provenance block from the raw map instead.
		var wire map[string]json.RawMessage
		if jerr := json.Unmarshal([]byte(req.User), &wire); jerr != nil {
			t.Fatalf("decode request user JSON: %v\n%s", jerr, req.User)
		}
		rawProv, ok := wire["provenance"]
		if !ok {
			t.Fatalf("wrapper request JSON has no provenance: %s", req.User)
		}
		var prov schema.Provenance
		if perr := json.Unmarshal([]byte(rawProv), &prov); perr != nil {
			t.Fatalf("decode provenance: %v", perr)
		}
		if prov != wantProvenanceBlock() {
			t.Fatalf("wrapper provenance = %+v, want the tag-rich block", prov)
		}
	}
	for _, fragment := range []string{`"provenance":{`, `"system":"S8"`, `"space":"synth-space"`,
		`"workspace":"synth-ws"`, `"session_class":"direct_human"`} {
		if !bytes.Contains([]byte(req.User), []byte(fragment)) {
			t.Errorf("request JSON missing %s in %s", fragment, req.User)
		}
	}
}

// wantProvenanceBlock is the tag-rich provenance the e2ProvenanceUnit must yield.
func wantProvenanceBlock() schema.Provenance {
	return schema.Provenance{
		System:       entry.SrcChat,
		Space:        "synth-space",
		Workspace:    "synth-ws",
		SessionClass: string(entry.SessionDirectHuman),
	}
}

// TestE2CheckObservationEmptyScopeKeepsNoScope drives one observation through
// the real check -> entry build path: no scope in the answer means the entry is
// accepted and carries no scopes (the new "not stated"), while an explicit
// global still records ScopeGlobal.
func TestE2CheckObservationEmptyScopeKeepsNoScope(t *testing.T) {
	c := &Curator{Cfg: Config{Language: "en"}}
	u := &Unit{
		Ref:    "chats/persona-synth-e2",
		Entity: "chats",
		Day:    "2026-12-06",
		Meta:   kbsrc.Meta{Kind: "assistant", Name: "Synth E2 Assistant Chat", Space: "synth-space", Tags: []string{"workspace:synth-ws"}},
		Lines:  []norm.Line{e2Line(1, "Before merging, show me the rollback plan first.")},
		Who:    map[int]string{1: entry.WhoSelf},
	}
	w := &verify.Window{
		Chat:  u.Ref,
		Day:   u.Day,
		Kind:  "assistant",
		All:   map[int]norm.Line{1: u.Lines[0]},
		Shown: map[int]bool{1: true},
	}
	base := func(scope string) schema.Observation {
		o := schema.Observation{
			Facet:      string(entry.Interaction),
			Text:       "Before merging a change, the assistant must show the rollback plan first.",
			Situation:  "A change is ready to merge",
			Choice:     "Show the rollback plan and wait for approval before merging",
			Domain:     entry.Work,
			Confidence: "high",
			Evidence:   []schema.Evidence{{N: 1, Quote: "show me the rollback plan first"}},
			Impact:     schema.ObsImpact{Moment: "every_turn", Action: "Show the rollback plan before merging"},
		}
		if scope != "" {
			o.Scope = scope
		}
		return o
	}
	r := c.checkObservation(w, u, nil, triage.TierOwn, base(nil))
	if r.rej != "" {
		t.Fatalf("scope-less observation rejected: %s %s", r.rej, r.note)
	}
	if r.e == nil {
		t.Fatal("checkObservation returned no entry")
	}
	if len(r.e.Scopes) != 0 {
		t.Fatalf("scope-less entry scopes = %+v, want empty (not stated)", r.e.Scopes)
	}

	rg := c.checkObservation(w, u, nil, triage.TierOwn, base("global"))
	if rg.rej != "" {
		t.Fatalf("global-scope observation rejected: %s %s", rg.rej, rg.note)
	}
	want := []entry.Scope{{Kind: entry.ScopeGlobal}}
	if !reflect.DeepEqual(rg.Scopes, want) {
		t.Fatalf("explicit global scopes = %+v, want %+v", rg.Scopes, want)
	}
}

// e2RosterParams pins the legacy standing selection with the online 16 KiB room
// and a fixed as-of day so the snapshot is deterministic.
func e2RosterParams() memsrc.Params {
	return memsrc.Params{Contribution: "memory", Limit: 200, ResidentBytes: 16384, AsOfDay: "2026-12-06"}
}

// e2RosterState builds a small synthetic population in the shape of the current
// persisted entries: active stable/shifting rules and an active people card,
// mirroring the selection facts pinned in memsrc's own tests. scoped=true gives
// every entry the old ingestion output (an explicit global scope); scoped=false
// gives the new E2 representation (no scope field).
func e2RosterState(t *testing.T, scoped bool) *store.State {
	t.Helper()
	withScope := func(e *entry.Entry) *entry.Scope {
		if scoped {
			e.Scopes = []entry.Scope{{Kind: entry.ScopeGlobal}}
		}
		return nil
	}
	es := map[string]*entry.Entry{
		"e2-i-stable": {
			ID: "e2-i-stable", Facet: entry.Interaction, Grain: entry.Class,
			Text: "report the conclusion first", Status: entry.Stable, Count: 5,
			Kinds: []string{"S1", "S8"}, Last: "2026-11-02", Tagged: true,
			Origin: entry.Behavior, Leverage: &entry.Leverage{Reach: entry.ReachCrossProject, Horizon: entry.HorizonLasting},
		},
		"e2-w-shift": {
			ID: "e2-w-shift", Facet: entry.Workflow, Text: "run the smoke test on project-x first",
			Status: entry.Shifting, Count: 3, Last: "2026-11-05", Tagged: true, Object: "project-x",
			Origin: entry.Behavior,
		},
		"e2-u-cand": {
			ID: "e2-u-cand", Facet: entry.Persona, Text: "synthetic persona note",
			Status: entry.Candidate, Count: 1, Last: "2026-11-06", Tagged: true, Origin: entry.Behavior,
		},
		"e2-j-dorm": {
			ID: "e2-j-dorm", Facet: entry.Judgement, Text: "prefer the smaller change",
			Status: entry.Dormant, Count: 2, Last: "2026-09-01", Tagged: true, Origin: entry.Behavior,
		},
		"e2-p-card": {
			ID: "e2-p-card", Facet: entry.People, Text: "prefers mail", Status: entry.Stable,
			Count: 1, Person: "person:pa", Last: "2026-11-01", Tagged: true, Origin: entry.Behavior,
		},
	}
	for _, e := range es {
		withScope(e)
	}
	return &store.State{
		Entries:  es,
		Contacts: map[string]*entry.Contact{"person:pa": {Person: "person:pa", Name: "Alex Park"}},
	}
}

// TestE2RosterGlobalAndEmptyScopeByteEquivalent is the core hard-constraint pin:
// the current per-turn roster pipeline must answer byte-identical wire pages for
// the old persisted shape ([global] on every entry) and the new E2 shape
// (empty scopes = "not stated"). The selection code is untouched by E2; this
// test fails if a scope reader starts distinguishing the two representations.
func TestE2RosterGlobalAndEmptyScopeByteEquivalent(t *testing.T) {
	memsrc.ClearPagePoolCache()
	stGlobal := e2RosterState(t, true)
	resG, cntG, err := memsrc.HubPageWith(stGlobal, nil, nil, e2RosterParams())
	if err != nil {
		t.Fatalf("HubPageWith global shape: %v", err)
	}
	memsrc.ClearPagePoolCache()
	stEmpty := e2RosterState(t, false)
	resE, cntE, err := memsrc.HubPageWith(stEmpty, nil, nil, e2RosterParams())
	if err != nil {
		t.Fatalf("HubPageWith empty shape: %v", err)
	}

	wantIDs := []string{"e2-i-stable", "e2-w-shift", "e2-p-card"}
	gotIDs := []string{}
	for _, e := range resG.Entries {
		gotIDs = append(gotIDs, e.ID)
	}
	if !reflect.DeepEqual(gotIDs, wantIDs) {
		t.Fatalf("current-shape hub roster ids = %v", gotIDs)
	}
	pageG, _ := json.Marshal(resG)
	pageE, _ := json.Marshal(resE)
	if !bytes.Equal(pageG, pageE) {
		t.Fatalf("roster page differs between [global] and empty scopes:\nG=%s\nE=%s", pageG, pageE)
	}
	cntGJSON, _ := json.Marshal(cntG)
	cntEJSON, _ := json.Marshal(cntE)
	if !bytes.Equal(cntGJSON, cntEJSON) {
		t.Fatalf("roster counts differ: G=%s %s", cntGJSON, cntEJSON)
	}
}

// TestE2RosterCurrentShapeGolden pins the exact deterministic roster snapshot
// for the current persisted shape (explicit scopes, legacy allocator, 16 KiB).
// The golden file is committed with this test; regenerate it only in the later
// E9 package that intentionally replaces the roster selection.
func TestE2RosterCurrentShapeGolden(t *testing.T) {
	memsrc.ClearPagePoolCache()
	st := e2RosterState(t, true)
	res, _, err := memsrc.HubPageWith(st, nil, nil, e2RosterParams())
	if err != nil {
		t.Fatal(err)
	}
	got, err := json.MarshalIndent(res, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')
	goldenPath := filepath.Join("testdata", "e2_roster_current.json")
	want, err := os.ReadFile(goldenPath)
	if err != nil {
		t.Fatalf("E2 roster golden %s: %v; snapshot:\n%s", goldenPath, err, got)
	}
	if !bytes.Equal(bytes.TrimSpace(want), bytes.TrimSpace(got)) {
		t.Fatalf("E2 roster golden mismatch; got snapshot:\n%s", got)
	}
}
