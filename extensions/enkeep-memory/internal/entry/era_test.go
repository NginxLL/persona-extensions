package entry

import (
	"encoding/json"
	"testing"
)

func histEv(day string) Evidence {
	return Evidence{Source: SrcChat, Ref: "chats/old-" + day, Day: day, Who: WhoSelf, Role: "user", Quote: "synthetic historical line " + day, Era: EraHistory}
}

func curEv(day string) Evidence {
	return Evidence{Source: SrcChat, Ref: "chats/new-" + day, Day: day, Who: WhoSelf, Role: "user", Quote: "synthetic current line " + day, Era: EraCurrent}
}

func TestEvidenceEraWeight(t *testing.T) {
	if w := EvidenceEraWeight(histEv("2024-01-01")); w != 0.5 {
		t.Fatalf("history weight = %v, want 0.5", w)
	}
	if w := EvidenceEraWeight(curEv("2026-11-01")); w != 1.0 {
		t.Fatalf("current weight = %v, want 1.0", w)
	}
	// Legacy evidence serialized before H4 has no era label: it is current, full weight.
	legacy := Evidence{Source: SrcChat, Ref: "chats/legacy", Day: "2026-01-01"}
	if w := EvidenceEraWeight(legacy); w != 1.0 {
		t.Fatalf("legacy empty-era weight = %v, want 1.0", w)
	}
	if EraOf(legacy) != EraCurrent {
		t.Fatalf("EraOf(legacy) = %q, want %q", EraOf(legacy), EraCurrent)
	}
}

func TestHistoryOnly(t *testing.T) {
	allHistory := &Entry{ID: "h1", Facet: World, Grain: Action, Origin: Behavior,
		Evidence: []Evidence{histEv("2024-05-01"), histEv("2024-05-02")}}
	if !HistoryOnly(allHistory) {
		t.Error("all era=history evidence must be HistoryOnly")
	}

	// Empty era is the legacy/current value: an old-dated entry without the label is not
	// history-only (100% backward compatibility with existing state.json).
	legacy := &Entry{ID: "h2", Facet: World, Grain: Action, Origin: Behavior,
		Evidence: []Evidence{{Ref: "chats/x", Day: "2023-01-01", Quote: "old but unlabelled"}}}
	if HistoryOnly(legacy) {
		t.Error("evidence with empty Era must count as current, not HistoryOnly")
	}

	mixed := &Entry{ID: "h3", Facet: Judgement, Grain: Action, Origin: Behavior,
		Evidence: []Evidence{histEv("2024-05-01"), curEv("2026-11-20")}}
	if HistoryOnly(mixed) {
		t.Error("mixed history+current evidence must not be HistoryOnly")
	}

	if HistoryOnly(nil) {
		t.Error("nil entry must not be HistoryOnly")
	}
	if HistoryOnly(&Entry{ID: "h4"}) {
		t.Error("entry without evidence must not be HistoryOnly")
	}

	// User-sovereign wake signals exclude the seal even when every evidence row is history.
	pinned := *allHistory
	pinned.Pinned = true
	if HistoryOnly(&pinned) {
		t.Error("pinned history entry must not be HistoryOnly")
	}

	selfReport := *allHistory
	selfReport.Origin = SelfReport
	if HistoryOnly(&selfReport) {
		t.Error("SelfReport origin must be excluded from HistoryOnly")
	}

	onboarding := *allHistory
	onboarding.Origin = FromOnboarding
	if HistoryOnly(&onboarding) {
		t.Error("FromOnboarding origin must be excluded from HistoryOnly")
	}

	confirmedSeed := *allHistory
	confirmedSeed.Origin = Seed
	confirmedSeed.TrustLevel = SeedTrustUserConfirmed
	confirmedSeed.Seed = &SeedInfo{Source: "import", ID: "s1", Kind: "fact"}
	if HistoryOnly(&confirmedSeed) {
		t.Error("user-confirmed Seed must be excluded from HistoryOnly")
	}

	hypothesisSeed := *allHistory
	hypothesisSeed.Origin = Seed
	hypothesisSeed.TrustLevel = SeedTrustHypothesis
	hypothesisSeed.Seed = &SeedInfo{Source: "import", ID: "s2", Kind: "fact"}
	if !HistoryOnly(&hypothesisSeed) {
		t.Error("hypothesis Seed with all-history evidence may be HistoryOnly")
	}

	rightVerdict := *allHistory
	rightVerdict.Verdicts = []Verdict{{Mark: "right", By: "user", At: "2026-12-01T00:00:00Z"}}
	if HistoryOnly(&rightVerdict) {
		t.Error("user manual right verdict must exclude HistoryOnly")
	}

	modelRight := *allHistory
	modelRight.Verdicts = []Verdict{{Mark: "right", By: "model", At: "2026-12-01T00:00:00Z"}}
	if !HistoryOnly(&modelRight) {
		t.Error("a model verdict is not a user wake signal")
	}

	userUnsure := *allHistory
	userUnsure.Verdicts = []Verdict{{Mark: "unsure", By: "user", At: "2026-12-01T00:00:00Z"}}
	if !HistoryOnly(&userUnsure) {
		t.Error("user 'unsure' is not a confirmation wake and may stay HistoryOnly")
	}
}

func TestIsEraClosedAndWake(t *testing.T) {
	sealed := &Entry{ID: "c1", Facet: People, Grain: Action, Origin: Behavior,
		Flags:    []string{FlagEraClosed},
		Evidence: []Evidence{histEv("2024-03-01")}}
	if !IsEraClosed(sealed) {
		t.Error("flagged entry with only history evidence must be era_closed")
	}
	if FlagEraClosed != "era_closed" {
		t.Fatalf("FlagEraClosed = %q, want era_closed (aligned with overview lifecycle)", FlagEraClosed)
	}

	// A flagged entry without the flag predicate's evidence shape still closes while no
	// wake signal exists.
	flaggedOnly := &Entry{ID: "c2", Flags: []string{FlagEraClosed}, Evidence: []Evidence{histEv("2024-03-01")}}
	if !IsEraClosed(flaggedOnly) {
		t.Error("flag + history evidence must be IsEraClosed")
	}

	// Wake 1: any real-time evidence row (including an explicit current label).
	wokenByEvidence := *sealed
	wokenByEvidence.Evidence = append(append([]Evidence{}, sealed.Evidence...), curEv("2026-11-20"))
	if IsEraClosed(&wokenByEvidence) {
		t.Error("current evidence must wake an era_closed entry")
	}
	if !HasCurrentEvidence(&wokenByEvidence) {
		t.Error("HasCurrentEvidence must see the current row")
	}

	// Wake 2: user pin.
	wokenByPin := *sealed
	wokenByPin.Pinned = true
	if IsEraClosed(&wokenByPin) {
		t.Error("Pinned must wake an era_closed entry")
	}

	// Wake 3: manual right verdict.
	wokenByRight := *sealed
	wokenByRight.Verdicts = []Verdict{{Mark: "right", By: "user"}}
	if IsEraClosed(&wokenByRight) {
		t.Error("user right verdict must wake an era_closed entry")
	}

	// An entry that never carried the flag and has only current evidence is not closed.
	current := &Entry{ID: "c3", Evidence: []Evidence{curEv("2026-11-20")}}
	if IsEraClosed(current) {
		t.Error("current-only entry must not be era_closed")
	}
}

func TestEraFieldJSONCompatibility(t *testing.T) {
	// New evidence serializes the era label with omitempty.
	withEra, err := json.Marshal(Evidence{Source: SrcChat, Day: "2024-01-01", Era: EraHistory})
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]any
	if err := json.Unmarshal(withEra, &raw); err != nil {
		t.Fatal(err)
	}
	if raw["era"] != EraHistory {
		t.Fatalf("serialized evidence missing era: %s", withEra)
	}

	withoutEra, err := json.Marshal(Evidence{Source: SrcChat, Ref: "chats/legacy", Day: "2026-01-01"})
	if err != nil {
		t.Fatal(err)
	}
	var legacyShape map[string]any
	if err := json.Unmarshal(withoutEra, &legacyShape); err != nil {
		t.Fatal(err)
	}
	if _, ok := legacyShape["era"]; ok {
		t.Fatalf("empty Era must be omitted by omitempty: %s", withoutEra)
	}

	// An old state.json evidence object without "era" unmarshals to "" and behaves current.
	var legacy Evidence
	if err := json.Unmarshal([]byte(`{"source":"S8","ref":"chats/x","day":"2023-05-01","quote":"old"}`), &legacy); err != nil {
		t.Fatal(err)
	}
	if legacy.Era != "" || EvidenceEraWeight(legacy) != 1.0 || HasCurrentEvidence(&Entry{Evidence: []Evidence{legacy}}) != true {
		t.Fatal("legacy evidence must deserialize as current-era")
	}
}

func TestEarliestEvidenceDay(t *testing.T) {
	e := &Entry{Evidence: []Evidence{histEv("2025-02-03"), histEv("2023-11-20"), histEv("2024-07-09")}}
	if got := EarliestEvidenceDay(e); got != "2023-11-20" {
		t.Fatalf("EarliestEvidenceDay = %q, want 2023-11-20", got)
	}
	if got := EarliestEvidenceDay(&Entry{}); got != "" {
		t.Fatalf("empty entry earliest day = %q, want empty", got)
	}
}

// P0-1 regression: the wake verdict is the LATEST user verdict, not "ever a right".
// A right later overridden by wrong/unsure must not keep a historical entry awake.
func TestHasUserRightVerdictUsesLatestUserVerdict(t *testing.T) {
	hist := []Evidence{histEv("2024-01-01")}

	rightThenWrong := &Entry{Evidence: hist, Verdicts: []Verdict{
		{Mark: "right", By: "user", At: "2026-01-01T00:00:00Z"},
		{Mark: "wrong", By: "user", At: "2026-02-01T00:00:00Z"},
	}}
	if HasUserRightVerdict(rightThenWrong) {
		t.Error("latest user verdict wrong must not count as a right confirmation")
	}
	if HistoryOnly(rightThenWrong) != true {
		t.Error("right then wrong must not wake HistoryOnly")
	}

	rightThenUnsure := &Entry{Evidence: hist, Verdicts: []Verdict{
		{Mark: "right", By: "user", At: "2026-01-01T00:00:00Z"},
		{Mark: "unsure", By: "user", At: "2026-02-01T00:00:00Z"},
	}}
	if HasUserRightVerdict(rightThenUnsure) {
		t.Error("latest user verdict unsure must not count as a right confirmation")
	}
	if !HistoryOnly(rightThenUnsure) || IsEraClosed(rightThenUnsure) != true {
		t.Error("right then unsure must leave the historical entry era-closed")
	}

	wrongThenRight := &Entry{Evidence: hist, Verdicts: []Verdict{
		{Mark: "wrong", By: "user", At: "2026-01-01T00:00:00Z"},
		{Mark: "right", By: "user", At: "2026-02-01T00:00:00Z"},
	}}
	if !HasUserRightVerdict(wrongThenRight) {
		t.Error("latest user verdict right must count as confirmation")
	}
	if HistoryOnly(wrongThenRight) {
		t.Error("wrong then right must wake HistoryOnly")
	}

	// A model verdict after a user right does not override the user's latest mark.
	userRightModelAfter := &Entry{Evidence: hist, Verdicts: []Verdict{
		{Mark: "right", By: "user", At: "2026-01-01T00:00:00Z"},
		{Mark: "wrong", By: "model", At: "2026-02-01T00:00:00Z"},
	}}
	if !HasUserRightVerdict(userRightModelAfter) {
		t.Error("the latest USER verdict is still right; a later model verdict must not change it")
	}
}
