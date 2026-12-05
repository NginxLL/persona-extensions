package store

import (
	"reflect"
	"testing"

	"github.com/nwverse/persona-extensions/extensions/enkeep-memory/internal/entry"
)

// Metric 8 (design §5.6/§5.7): untouched epoch-sealed entries are selected straight into
// the cold tier even when they carry high-signal flags or a recent Last; user-touched
// entries (pinned / edited / verdict) stay hot. Synthetic fixtures only.
func TestH4Metric8_TieringSendsUntouchedEraClosedToCold(t *testing.T) {
	asOf := "2026-12-05"

	// Untouched sealed candidate with a durable high-signal flag and a recent Last:
	// without the era rule ColdHotReason would return "high_signal" and keep it hot.
	sealed := &entry.Entry{
		ID: "h4-cold-sealed", Facet: entry.World, Grain: entry.Action, Origin: entry.Behavior,
		Status: entry.Candidate, Last: "2026-12-01",
		Flags:    []string{entry.FlagEraClosed, "durable"},
		Evidence: []entry.Evidence{{Ref: "chats/old-recent", Day: "2026-12-01", Era: entry.EraHistory, Quote: "synthetic sealed fact"}},
	}
	if why := ColdHotReason(sealed, asOf); why != "" {
		t.Fatalf("untouched sealed entry hot reason = %q, want empty (cold eligible)", why)
	}
	if !ColdEligible(sealed, asOf) {
		t.Fatal("ColdEligible must be true for an untouched era_closed entry")
	}

	// An old-day sealed entry is cold as well.
	old := &entry.Entry{
		ID: "h4-cold-old", Facet: entry.World, Grain: entry.Action, Origin: entry.Behavior,
		Status: entry.Candidate, Last: "2024-05-01",
		Flags:    []string{entry.FlagEraClosed},
		Evidence: []entry.Evidence{{Ref: "chats/old", Day: "2024-05-01", Era: entry.EraHistory, Quote: "synthetic old fact"}},
	}
	if why := ColdHotReason(old, asOf); why != "" {
		t.Fatalf("old sealed entry hot reason = %q, want empty", why)
	}

	// User touch keeps the entry hot via the existing precedence cases.
	pinned := *sealed
	pinned.ID = "h4-cold-pinned"
	pinned.Pinned = true
	if why := ColdHotReason(&pinned, asOf); why != "pinned" {
		t.Errorf("pinned sealed entry hot reason = %q, want %q", why, "pinned")
	}

	edited := *sealed
	edited.ID = "h4-cold-edited"
	edited.User = &entry.UserEdit{Text: "synthetic user edit", At: "2026-12-02T00:00:00Z"}
	if why := ColdHotReason(&edited, asOf); why != "user" {
		t.Errorf("edited sealed entry hot reason = %q, want %q", why, "user")
	}

	verdicted := *sealed
	verdicted.ID = "h4-cold-verdict"
	verdicted.Verdicts = []entry.Verdict{{Mark: "right", By: "user", At: "2026-12-02T00:00:00Z"}}
	if why := ColdHotReason(&verdicted, asOf); why != "marked" {
		t.Errorf("user-verdicted sealed entry hot reason = %q, want %q", why, "marked")
	}

	st := &State{Entries: map[string]*entry.Entry{
		sealed.ID:    sealed,
		old.ID:       old,
		pinned.ID:    &pinned,
		edited.ID:    &edited,
		verdicted.ID: &verdicted,
	}}
	sel := SelectCold(st, asOf, nil)
	cold := map[string]bool{}
	for _, id := range sel.Cold {
		cold[id] = true
	}
	if !cold[sealed.ID] || !cold[old.ID] {
		t.Errorf("untouched era_closed entries must be in SelectCold.Cold: %v", sel.Cold)
	}
	for _, id := range []string{pinned.ID, edited.ID, verdicted.ID} {
		if cold[id] {
			t.Errorf("user-touched era_closed entry %s must stay hot", id)
		}
	}
	if sel.ByReason["era_closed"] < 2 {
		t.Errorf("ByReason[era_closed] = %d, want >= 2 (got %+v)", sel.ByReason["era_closed"], sel.ByReason)
	}
}

// The streaming selection path shares ColdHotReason, so it reaches the same verdict;
// SelectColdStreaming falls back to SelectCold without a cold store.
func TestH4Metric8_StreamingSelectionSharesEraRule(t *testing.T) {
	st := &State{Entries: map[string]*entry.Entry{
		"h4-stream-sealed": {
			ID: "h4-stream-sealed", Facet: entry.World, Grain: entry.Action, Origin: entry.Behavior,
			Status: entry.Candidate, Last: "2024-05-01", Flags: []string{entry.FlagEraClosed},
			Evidence: []entry.Evidence{{Ref: "chats/x", Day: "2024-05-01", Era: entry.EraHistory}},
		},
	}}
	sel, err := SelectColdStreaming(st, "2026-12-05", nil)
	if err != nil {
		t.Fatalf("SelectColdStreaming: %v", err)
	}
	found := false
	for _, id := range sel.Cold {
		if id == "h4-stream-sealed" {
			found = true
		}
	}
	if !found {
		t.Fatalf("streaming selection did not cold-place the era_closed entry: %+v", sel.Cold)
	}
}

// P0-3: with a real v2 cold store on disk that is NOT loaded, SelectColdStreaming must
// classify era_closed entries with the same reason codes as SelectCold (the coldReasonCode
// mapper gained the era_closed branch) and produce a DeepEqual ColdSelection. The fixture
// includes a untouched pure-history GuardrailExempt entry that the reordered ColdHotReason
// must send cold BEFORE the guardrail precedence.
func TestH4P03SelectColdStreamingEraClosedEqualsFull(t *testing.T) {
	t.Setenv("ENKEEP_COLD_TIER", "on")
	dir := t.TempDir()
	st, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	asOf := "2026-12-05"
	st.Lock()
	st.S.ActiveDays = []string{"2026-08-01", "2026-11-28", asOf}

	eraGuard := synthColdEntry("h4-p03-era-guard", entry.Interaction, entry.Action,
		"synthetic old guardrail from the historical corpus", entry.Stable, "2024-05-01")
	eraGuard.GuardrailExempt = true
	eraGuard.Clock = entry.ClockGuardrail
	eraGuard.Last = "2024-05-01"
	eraGuard.Evidence = []entry.Evidence{{
		Source: entry.SrcChat, Ref: "chats/eg1", Day: "2024-05-01",
		Who: entry.WhoSelf, Role: "user", Quote: "synthetic old guardrail", Era: entry.EraHistory,
	}}

	eraAction := synthColdEntry("h4-p03-era-action", entry.World, entry.Action,
		"synthetic old world fact", entry.Candidate, "2024-06-01")
	eraAction.Flags = []string{entry.FlagEraClosed, "durable"}
	eraAction.Last = "2024-06-01"
	eraAction.Evidence = []entry.Evidence{{
		Source: entry.SrcChat, Ref: "chats/ea1", Day: "2024-06-01",
		Quote: "synthetic old fact", Era: entry.EraHistory,
	}}

	pinnedEra := synthColdEntry("h4-p03-era-pinned", entry.People, entry.Action,
		"pinned historical person", entry.Candidate, "2024-07-01")
	pinnedEra.Pinned = true
	pinnedEra.Evidence = []entry.Evidence{{
		Source: entry.SrcChat, Ref: "chats/ep1", Day: "2024-07-01", Era: entry.EraHistory,
	}}

	dormant := synthColdEntry("h4-p03-dormant", entry.Workflow, entry.Action,
		"old dormant action", entry.Dormant, "2026-08-01")

	for _, e := range []*entry.Entry{eraGuard, eraAction, pinnedEra, dormant} {
		st.S.Entries[e.ID] = e
	}
	if err := st.Save(); err != nil {
		t.Fatal(err)
	}
	if err := st.Retier(asOf); err != nil {
		t.Fatal(err)
	}
	st.Unlock()

	// Direct precedence check on the fixtures: the pure-history guardrail is cold-eligible.
	if why := ColdHotReason(eraGuard, asOf); why != "" {
		t.Fatalf("pure-history guardrail ColdHotReason = %q, want empty (era rule before guardrail)", why)
	}

	// 1. Streaming selection against the unloaded v2 cold store.
	reStream, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	reStream.Lock()
	selStream, err := SelectColdStreaming(reStream.S, asOf, nil)
	reStream.Unlock()
	if err != nil {
		t.Fatalf("SelectColdStreaming: %v", err)
	}
	if reStream.ColdLoaded() {
		t.Fatal("SelectColdStreaming must not load the cold tier into memory")
	}
	coldSet := map[string]bool{}
	for _, id := range selStream.Cold {
		coldSet[id] = true
	}
	if !coldSet[eraGuard.ID] || !coldSet[eraAction.ID] {
		t.Fatalf("era_closed entries must be cold in streaming selection: %v", selStream.Cold)
	}
	if coldSet[pinnedEra.ID] {
		t.Error("pinned era entry must stay hot")
	}
	if got := selStream.ByReason["era_closed"]; got < 2 {
		t.Fatalf("streaming ByReason[era_closed] = %d, want >= 2: %+v", got, selStream.ByReason)
	}

	// 2. Reference SelectCold with the cold tier loaded into the full corpus.
	reFull, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	reFull.Lock()
	rel, err := reFull.AcquireCold()
	if err != nil {
		t.Fatalf("AcquireCold: %v", err)
	}
	selFull := SelectCold(reFull.S, asOf, nil)
	rel()
	reFull.Unlock()

	if !reflect.DeepEqual(selStream, selFull) {
		t.Fatalf("SelectColdStreaming != SelectCold:\nstream=%+v\nfull  =%+v", selStream, selFull)
	}
	if selFull.ByReason["era_closed"] < 2 {
		t.Fatalf("full ByReason[era_closed] = %d, want >= 2", selFull.ByReason["era_closed"])
	}
}
