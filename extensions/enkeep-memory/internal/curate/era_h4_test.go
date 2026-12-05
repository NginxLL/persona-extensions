package curate

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nwverse/persona-extensions/extensions/enkeep-memory/internal/entry"
	"github.com/nwverse/persona-extensions/extensions/enkeep-memory/internal/ledger"
	"github.com/nwverse/persona-extensions/extensions/enkeep-memory/internal/store"
)

// Synthetic English H4 regression fixtures. Every name, quote and date is invented; no
// real person, machine or path appears. These tests pin the design §7 H4 acceptance
// metrics 1-5 and the §5.7 six-face admission contract.

const h4Today = "2026-12-05"

func h4Curator(t *testing.T) *Curator {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	return &Curator{St: st, Loc: time.UTC, Now: func() time.Time { return now }}
}

// h4LiveDays returns 20 consecutive real-time active days ending at h4Today.
func h4LiveDays() []string {
	end, _ := time.Parse("2006-01-02", h4Today)
	out := make([]string, 0, 20)
	for i := 19; i >= 0; i-- {
		out = append(out, end.AddDate(0, 0, -i).Format("2006-01-02"))
	}
	return out
}

func h4HistEv(ref, day string) entry.Evidence {
	return entry.Evidence{
		Source: entry.SrcChat, Ref: ref, Day: day, Who: entry.WhoSelf, Role: "user",
		Quote: "synthetic historical statement for " + ref + " on " + day, Era: entry.EraHistory,
	}
}

func h4CurEv(ref, day string) entry.Evidence {
	return entry.Evidence{
		Source: entry.SrcChat, Ref: ref, Day: day, Who: entry.WhoSelf, Role: "user",
		Quote: "synthetic current statement for " + ref + " on " + day, Era: entry.EraCurrent,
	}
}

// h4HistoryVariants returns the §7 metric-1 matrix: every clock and shortcut class that
// used to promote old evidence must now be capped at Candidate with era_closed.
func h4HistoryVariants() []*entry.Entry {
	return []*entry.Entry{
		{
			ID: "h4-guardrail", Facet: entry.Interaction, Grain: entry.Action, Origin: entry.Behavior,
			Clock: entry.ClockGuardrail, MemoryClass: entry.ClassUniversalContract, Type: entry.LedgerKindGuardrail,
			GuardrailExempt: true, Status: entry.Stable, First: "2024-01-10", Last: "2024-02-01",
			Evidence: []entry.Evidence{h4HistEv("chats/g1", "2024-01-10"), h4HistEv("chats/g2", "2024-02-01")},
		},
		{
			ID: "h4-durable", Facet: entry.Interaction, Grain: entry.Action, Origin: entry.Behavior,
			Flags: []string{"durable"}, Status: entry.Candidate, First: "2024-03-01", Last: "2024-03-02",
			Evidence: []entry.Evidence{h4HistEv("chats/d1", "2024-03-01"), h4HistEv("chats/d2", "2024-03-02")},
		},
		{
			ID: "h4-self-fact", Facet: entry.Persona, Grain: entry.Action, Origin: entry.Behavior,
			Type: "role", Status: entry.Candidate, First: "2023-06-01", Last: "2023-06-01",
			Evidence: []entry.Evidence{{
				Source: entry.SrcChat, Ref: "chats/sf1", Day: "2023-06-01", Who: entry.WhoSelf, Role: "user",
				Quote: "I worked as a junior designer at a small studio back then.", Era: entry.EraHistory,
			}},
		},
		{
			ID: "h4-person-fact", Facet: entry.People, Grain: entry.Action, Origin: entry.Behavior,
			Part: entry.PartFact, Person: "person:old-alice", Status: entry.Candidate,
			First: "2024-04-01", Last: "2024-04-01",
			Evidence: []entry.Evidence{{
				Source: entry.SrcChat, Ref: "chats/pf1", Day: "2024-04-01", Who: "person:old-alice", Role: "other",
				Quote: "Alice led the old platform team in 2024.", Era: entry.EraHistory,
			}},
		},
		{
			ID: "h4-world-oneshot", Facet: entry.World, Grain: entry.Action, Origin: entry.Behavior,
			Status: entry.Candidate, First: "2023-09-01", Last: "2023-09-01",
			Evidence: []entry.Evidence{{
				Source: entry.SrcChat, Ref: "chats/w1", Day: "2023-09-01",
				Quote: "The old office was on Market Street.", Era: entry.EraHistory,
			}},
		},
		{
			ID: "h4-clock-b-declaration", Facet: entry.Persona, Grain: entry.Action, Origin: entry.Behavior,
			Clock: entry.ClockDeclaration, MemoryClass: entry.ClassCoreProfile, Type: "background",
			Status: entry.Stable, First: "2022-11-01", Last: "2022-11-01",
			Evidence: []entry.Evidence{h4HistEv("chats/cb1", "2022-11-01")},
		},
		{
			ID: "h4-clock-c-ephemeral", Facet: entry.World, Grain: entry.Action, Origin: entry.Behavior,
			Clock: entry.ClockEphemeral, MemoryClass: entry.ClassEphemeral, Type: "status",
			Status: entry.Stable, First: "2024-05-01", Last: "2024-05-01",
			Evidence: []entry.Evidence{h4HistEv("chats/ce1", "2024-05-01")},
		},
	}
}

// Metric 1 (Settle level): every all-history variant caps Candidate with an era_closed
// reason and ask=false, regardless of clock or the one-shot/self/person/durable shortcuts.
func TestH4Metric1_SettleCapsAllHistoryAndNeverAsks(t *testing.T) {
	s := &store.State{ActiveDays: h4LiveDays()}
	for _, e := range h4HistoryVariants() {
		if !entry.HistoryOnly(e) || !entry.IsEraClosed(e) {
			t.Errorf("%s: fixture must be HistoryOnly/IsEraClosed", e.ID)
		}
		d, ask := Settle(s, e, Tally{}, h4Today)
		if d.Status != entry.Candidate {
			t.Errorf("%s: Settle status = %s (%s), want candidate", e.ID, d.Status, d.Why)
		}
		if ask {
			t.Errorf("%s: history-only settle must return ask=false", e.ID)
		}
		if !strings.Contains(d.Why, entry.FlagEraClosed) {
			t.Errorf("%s: reason %q must mark era_closed", e.ID, d.Why)
		}
	}

	// The T0 origins the spec excludes keep their normal stable path: a SelfReport entry
	// with history-labelled evidence is not sealed.
	selfReport := &entry.Entry{
		ID: "h4-selfreport", Facet: entry.Persona, Grain: entry.Action, Origin: entry.SelfReport,
		Status: entry.Candidate, Evidence: []entry.Evidence{h4HistEv("chats/sr1", "2024-01-01")},
	}
	if entry.HistoryOnly(selfReport) {
		t.Fatal("SelfReport must be excluded from HistoryOnly")
	}
	d, ask := Settle(s, selfReport, Tally{}, h4Today)
	if d.Status != entry.Stable || ask {
		t.Fatalf("SelfReport exclusion: status=%s ask=%v (%s), want stable/false", d.Status, ask, d.Why)
	}
}

// Metric 1 (write-back level): settleSubset persists FlagEraClosed on every sealed entry
// and leaves zero Stable entries among the historical matrix.
func TestH4Metric1_SettleWritebackSealsFlagsAndZeroStable(t *testing.T) {
	c := h4Curator(t)
	c.St.Lock()
	defer c.St.Unlock()
	s := c.St.S
	s.ActiveDays = h4LiveDays()
	variants := h4HistoryVariants()
	for _, e := range variants {
		s.Entries[e.ID] = e
	}
	run := &store.Run{ID: "h4-m1", Counts: map[string]int{}}
	c.St.BeginEventBatch()
	c.settleSubset(h4Today, run, nil)
	if err := c.St.EndEventBatch(); err != nil {
		t.Fatalf("EndEventBatch: %v", err)
	}
	stable := 0
	for _, e := range s.Entries {
		if e.Status == entry.Stable {
			stable++
		}
		if !slices.Contains(e.Flags, entry.FlagEraClosed) {
			t.Errorf("%s: flag %q not persisted (flags=%v)", e.ID, entry.FlagEraClosed, e.Flags)
		}
	}
	if stable != 0 {
		t.Fatalf("Stable count among all-history entries = %d, want 0", stable)
	}
	if got := run.Counts["era_closed_sealed"]; got != len(variants) {
		t.Fatalf("era_closed_sealed count = %d, want %d", got, len(variants))
	}
	// Idempotent second pass: no new seal events/counts and flags stay exactly once.
	run2 := &store.Run{ID: "h4-m1-again", Counts: map[string]int{}}
	c.St.BeginEventBatch()
	c.settleSubset(h4Today, run2, nil)
	if err := c.St.EndEventBatch(); err != nil {
		t.Fatalf("second EndEventBatch: %v", err)
	}
	if run2.Counts["era_closed_sealed"] != 0 {
		t.Fatalf("second pass sealed %d entries, want 0 (idempotent)", run2.Counts["era_closed_sealed"])
	}
	for _, e := range s.Entries {
		n := 0
		for _, f := range e.Flags {
			if f == entry.FlagEraClosed {
				n++
			}
		}
		if n != 1 {
			t.Errorf("%s: era_closed flag count = %d, want exactly 1", e.ID, n)
		}
	}
}

// Metric 2: a sealed history entry is woken by added real-time evidence: the flag is removed
// and the entry promotes to Stable under the original count rules.
func TestH4Metric2_WakeByCurrentEvidencePromotesAndClearsFlag(t *testing.T) {
	c := h4Curator(t)
	c.St.Lock()
	defer c.St.Unlock()
	s := c.St.S
	s.ActiveDays = h4LiveDays()
	e := &entry.Entry{
		ID: "h4-wake", Facet: entry.Workflow, Grain: entry.Action, Origin: entry.Behavior,
		Status: entry.Candidate, First: "2024-05-01", Last: "2024-05-02",
		Evidence: []entry.Evidence{h4HistEv("chats/old1", "2024-05-01"), h4HistEv("chats/old2", "2024-05-02")},
	}
	s.Entries[e.ID] = e

	run1 := &store.Run{ID: "h4-m2-seal", Counts: map[string]int{}}
	c.St.BeginEventBatch()
	c.settleSubset(h4Today, run1, nil)
	if err := c.St.EndEventBatch(); err != nil {
		t.Fatal(err)
	}
	if e.Status != entry.Candidate || !slices.Contains(e.Flags, entry.FlagEraClosed) {
		t.Fatalf("phase 1: status=%s flags=%v, want candidate+era_closed", e.Status, e.Flags)
	}

	// H3-style ingestion appends real-time evidence on two active days.
	d1, d2 := "2026-11-20", "2026-11-21"
	e.Evidence = append(e.Evidence, h4CurEv("chats/new1", d1), h4CurEv("chats/new2", d2))
	e.Last = d2

	run2 := &store.Run{ID: "h4-m2-wake", Counts: map[string]int{}}
	c.St.BeginEventBatch()
	c.settleSubset(h4Today, run2, nil)
	if err := c.St.EndEventBatch(); err != nil {
		t.Fatal(err)
	}
	if e.Status != entry.Stable {
		t.Fatalf("phase 2: status = %s, want stable", e.Status)
	}
	if slices.Contains(e.Flags, entry.FlagEraClosed) {
		t.Errorf("phase 2: era_closed flag still present: %v", e.Flags)
	}
	if run2.Counts["era_closed_woken"] != 1 {
		t.Fatalf("era_closed_woken = %d, want 1", run2.Counts["era_closed_woken"])
	}
}

// Metric 3: mixed evidence applies the 0.5 history weight and counts only real-time days
// toward stableMinDays; two current days plus history corroboration promote normally.
func TestH4Metric3_MixedEvidenceHalfWeightAndCurrentDays(t *testing.T) {
	s := &store.State{ActiveDays: h4LiveDays()}

	oneCurrent := &entry.Entry{
		ID: "h4-mix-one", Facet: entry.Judgement, Grain: entry.Action, Origin: entry.Behavior,
		Status: entry.Candidate,
		Evidence: []entry.Evidence{
			h4CurEv("chats/c1", "2026-11-20"),
			h4HistEv("chats/h1", "2024-01-01"), h4HistEv("chats/h2", "2024-01-02"), h4HistEv("chats/h3", "2024-01-03"),
		},
	}
	t1 := tally(&store.State{Entries: map[string]*entry.Entry{oneCurrent.ID: oneCurrent}}, oneCurrent)
	weighted, currentDays := eraWeightedFor(t1)
	if weighted != 2.5 {
		t.Fatalf("one-current mixed weighted For = %v, want 2.5 (1 + 3*0.5)", weighted)
	}
	if len(currentDays) != 1 || currentDays[0] != "2026-11-20" {
		t.Fatalf("currentDays = %v, want [2026-11-20]", currentDays)
	}
	d, ask := Settle(s, oneCurrent, t1, h4Today)
	if d.Status != entry.Candidate || ask {
		t.Fatalf("one real-time day must not reach stableMinDays: status=%s ask=%v (%s)", d.Status, ask, d.Why)
	}

	twoCurrent := &entry.Entry{
		ID: "h4-mix-two", Facet: entry.Judgement, Grain: entry.Action, Origin: entry.Behavior,
		Status: entry.Candidate,
		Evidence: []entry.Evidence{
			h4CurEv("chats/c1", "2026-11-20"), h4CurEv("chats/c2", "2026-11-21"),
			h4HistEv("chats/h1", "2024-01-01"), h4HistEv("chats/h2", "2024-01-02"), h4HistEv("chats/h3", "2024-01-03"),
		},
	}
	t2 := tally(&store.State{Entries: map[string]*entry.Entry{twoCurrent.ID: twoCurrent}}, twoCurrent)
	w2, cd2 := eraWeightedFor(t2)
	if w2 != 3.5 || len(cd2) != 2 {
		t.Fatalf("two-current mixed weighted=(%v,%v), want 3.5 and 2 days", w2, cd2)
	}
	d2, _ := Settle(s, twoCurrent, t2, h4Today)
	if d2.Status != entry.Stable {
		t.Fatalf("two current days + 0.5-weight history should promote: %s (%s)", d2.Status, d2.Why)
	}

	// Exact formula on a hand-built tally: currentFor=2 + 0.5*historyFor=2 => 3.0.
	crafted := Tally{For: []occurrence{
		{ref: "c1", day: "2026-11-20", eraWeight: 1},
		{ref: "c2", day: "2026-11-21", eraWeight: 1},
		{ref: "h1", day: "2024-01-01", eraWeight: 0.5},
		{ref: "h2", day: "2024-01-02", eraWeight: 0.5},
	}}
	if w, days := eraWeightedFor(crafted); w != 3.0 || len(days) != 2 {
		t.Fatalf("formula tally = (%v,%v), want (3.0,[two days])", w, days)
	}
}

// Metric 4: noteActiveDays never merges days contributed only by era=history evidence;
// 100 synthetic history days leave s.ActiveDays untouched apart from real-time days.
func TestH4Metric4_NoteActiveDaysFiltersHistoryDays(t *testing.T) {
	c := h4Curator(t)
	s := c.St.S
	s.ActiveDays = []string{"2026-11-20", "2026-11-21"}

	var histEv []entry.Evidence
	for i := 0; i < 100; i++ {
		day := fmt.Sprintf("2024-%02d-%02d", 1+i/28, 1+i%28)
		histEv = append(histEv, h4HistEv(fmt.Sprintf("chats/h%03d", i), day))
	}
	historyEntry := &entry.Entry{
		ID: "h4-active-hist", Facet: entry.World, Grain: entry.Action, Origin: entry.Behavior,
		First: "2024-01-01", Last: "2024-12-31", Evidence: histEv,
	}
	liveEntry := &entry.Entry{
		ID: "h4-active-live", Facet: entry.Judgement, Grain: entry.Action, Origin: entry.Behavior,
		First: "2026-11-20", Last: "2026-12-01",
		Evidence: []entry.Evidence{h4CurEv("chats/live1", "2026-12-01")},
	}
	s.Entries = map[string]*entry.Entry{historyEntry.ID: historyEntry, liveEntry.ID: liveEntry}

	c.noteActiveDays(h4Today)
	for _, d := range s.ActiveDays {
		if strings.HasPrefix(d, "2024-") {
			t.Fatalf("history-only day %q leaked into s.ActiveDays", d)
		}
	}
	want := []string{"2026-11-20", "2026-11-21", "2026-12-01"}
	if !slices.Equal(s.ActiveDays, want) {
		t.Fatalf("ActiveDays = %v, want %v", s.ActiveDays, want)
	}
	// quietDays only counts real active days after Last: the 100 old days are invisible.
	if q := quietDays(s, "2026-11-21", h4Today); q != 1 {
		t.Fatalf("quietDays after 2026-11-21 = %d, want 1 (only 2026-12-01)", q)
	}

	// The streaming entry point delegates to the same era-aware core without a cold store.
	c.noteActiveDaysStreaming(h4Today)
	if len(s.ActiveDays) != len(want) {
		t.Fatalf("streaming noteActiveDays changed ActiveDays to %v", s.ActiveDays)
	}
}

// Metric 5: CommitmentsDue and markCommitments ignore epoch-sealed historical promises.
func TestH4Metric5_CommitmentsDueIgnoresHistorical(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := st.S
	historyCommit := &entry.Entry{
		ID: "h4-cm-hist", Facet: entry.People, Grain: entry.Action, Origin: entry.Behavior,
		Part: entry.PartCommitment, Person: "person:old-friend",
		Commitment: &entry.Commitment{From: entry.WhoSelf, To: "person:old-friend", What: "send the old documents", Due: "2024-01-15"},
		Evidence:   []entry.Evidence{h4HistEv("chats/cmh", "2024-01-10")},
	}
	dueSoon := &entry.Entry{
		ID: "h4-cm-due", Facet: entry.People, Grain: entry.Action, Origin: entry.Behavior,
		Part: entry.PartCommitment, Person: "person:new-colleague",
		Commitment: &entry.Commitment{From: entry.WhoSelf, To: "person:new-colleague", What: "reply about the launch", Due: "2026-12-07"},
		Evidence:   []entry.Evidence{h4CurEv("chats/cmd", "2026-12-01")},
	}
	overdue := &entry.Entry{
		ID: "h4-cm-over", Facet: entry.People, Grain: entry.Action, Origin: entry.Behavior,
		Part: entry.PartCommitment, Person: "person:new-manager",
		Commitment: &entry.Commitment{From: "person:new-manager", To: entry.WhoSelf, What: "review the draft", Due: "2026-11-20"},
		Evidence:   []entry.Evidence{h4CurEv("chats/cmo", "2026-11-20")},
	}
	doneHistory := &entry.Entry{
		ID: "h4-cm-done", Facet: entry.People, Grain: entry.Action, Origin: entry.Behavior,
		Part:       entry.PartCommitment,
		Commitment: &entry.Commitment{From: entry.WhoSelf, To: "person:old-friend", What: "return the book", Due: "2024-01-01", Done: "2024-01-02"},
		Evidence:   []entry.Evidence{h4HistEv("chats/cmdone", "2024-01-01")},
	}
	s.Entries = map[string]*entry.Entry{
		historyCommit.ID: historyCommit, dueSoon.ID: dueSoon, overdue.ID: overdue, doneHistory.ID: doneHistory,
	}

	due, overdueList := CommitmentsDue(s, h4Today)
	if len(due) != 1 || due[0].ID != dueSoon.ID {
		t.Fatalf("due = %v, want only %s", idsOf(due), dueSoon.ID)
	}
	if len(overdueList) != 1 || overdueList[0].ID != overdue.ID {
		t.Fatalf("overdue = %v, want only %s", idsOf(overdueList), overdue.ID)
	}

	c := &Curator{St: st, Loc: time.UTC, Now: func() time.Time {
		return time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	}}
	st.Lock()
	defer st.Unlock()
	run := &store.Run{ID: "h4-m5", Counts: map[string]int{}}
	d, o := c.markCommitments(h4Today, run)
	if d != 1 || o != 1 {
		t.Fatalf("markCommitments counts due=%d overdue=%d, want 1/1", d, o)
	}
	if slices.Contains(historyCommit.Flags, PossiblyOverdue) {
		t.Errorf("historical commitment got PossiblyOverdue flag: %v", historyCommit.Flags)
	}
	if !slices.Contains(overdue.Flags, PossiblyOverdue) {
		t.Errorf("current overdue commitment missing PossiblyOverdue: %v", overdue.Flags)
	}
}

func idsOf(es []*entry.Entry) []string {
	out := make([]string, 0, len(es))
	for _, e := range es {
		out = append(out, e.ID)
	}
	return out
}

// §5.7 six-face admission guard for the H3 executor.
func TestH4SixFaceAdmissionAndWorldAnchor(t *testing.T) {
	histEntry := func(f entry.Facet) *entry.Entry {
		return &entry.Entry{Facet: f, Grain: entry.Action, Origin: entry.Behavior,
			Evidence: []entry.Evidence{h4HistEv("chats/adm1", "2024-01-15")}}
	}
	if HistoryEntryAdmitted(entry.Interaction, histEntry(entry.Interaction)) {
		t.Error("pure-history interaction entry must be rejected")
	}
	if HistoryEntryAdmitted(entry.Tools, histEntry(entry.Tools)) {
		t.Error("pure-history tools entry must be rejected")
	}
	for _, f := range []entry.Facet{entry.Judgement, entry.Workflow, entry.World, entry.People, entry.Persona} {
		if !HistoryEntryAdmitted(f, histEntry(f)) {
			t.Errorf("pure-history %s entry must be admitted under the capped/marked lifecycle", f)
		}
	}
	// Mixed evidence always goes through the normal admission path.
	mixed := histEntry(entry.Interaction)
	mixed.Evidence = append(mixed.Evidence, h4CurEv("chats/adm2", "2026-11-01"))
	if !HistoryEntryAdmitted(entry.Interaction, mixed) {
		t.Error("mixed interaction entry must be admitted to normal rules")
	}
	// World historical facts get their time anchor.
	w := histEntry(entry.World)
	month := ApplyHistoryTimeAnchor(w)
	if month != "2024-01" || w.ValidFrom != "2024-01-15" {
		t.Fatalf("world anchor month=%q validFrom=%q, want 2024-01 / 2024-01-15", month, w.ValidFrom)
	}
	// An existing ValidFrom is never overwritten.
	w2 := histEntry(entry.World)
	w2.ValidFrom = "2023-12-01"
	ApplyHistoryTimeAnchor(w2)
	if w2.ValidFrom != "2023-12-01" {
		t.Fatalf("existing ValidFrom overwritten: %q", w2.ValidFrom)
	}
}

// The weekly report's dormant ask list excludes era_closed entries even if a legacy
// asked_dormant flag is present.
func TestH4WeeklyAskListExcludesEraClosed(t *testing.T) {
	c := h4Curator(t)
	s := c.St.S
	sealed := &entry.Entry{
		ID: "h4-ask", Facet: entry.Judgement, Grain: entry.Class, Origin: entry.Behavior,
		Text:   "Synthetic sealed historical judgement about old workflows",
		Status: entry.Stable, Flags: []string{flagAskedDormant, entry.FlagEraClosed},
		Evidence: []entry.Evidence{h4HistEv("chats/ask1", "2024-01-01")},
	}
	live := &entry.Entry{
		ID: "h4-ask-live", Facet: entry.Judgement, Grain: entry.Class, Origin: entry.Behavior,
		Text:   "Synthetic current judgement about present workflows",
		Status: entry.Stable, Flags: []string{flagAskedDormant},
		Evidence: []entry.Evidence{h4CurEv("chats/ask2", "2026-11-20")},
	}
	s.Entries = map[string]*entry.Entry{sealed.ID: sealed, live.ID: live}
	var b strings.Builder
	c.entriesReport(&b, &store.Run{ID: "h4-report", Counts: map[string]int{}})
	report := b.String()
	if strings.Contains(report, sealed.Text) {
		t.Error("era_closed entry text must not appear in the weekly ask list")
	}
	if !strings.Contains(report, live.Text) {
		t.Error("live flagged entry should still appear in the weekly ask list")
	}
}

// P0-2: mergeOccurrence keys on (ref, day) and keeps the max epoch weight, preserving the
// "one per entry, session and day" invariant once occurrences carry an era weight.
func TestH4P02MergeOccurrenceDedupByRefDay(t *testing.T) {
	dst := []occurrence{{ref: "chats/a", day: "2024-05-01", eraWeight: 0.5}}
	dst = mergeOccurrence(dst, occurrence{ref: "chats/a", day: "2024-05-01", eraWeight: 1})
	if len(dst) != 1 || dst[0].eraWeight != 1 {
		t.Fatalf("same (ref,day) must merge to one max-weight occurrence: %+v", dst)
	}
	dst = mergeOccurrence(dst, occurrence{ref: "chats/a", day: "2024-05-01", eraWeight: 0.5})
	if len(dst) != 1 || dst[0].eraWeight != 1 {
		t.Fatalf("a lower weight must not reduce the merged weight: %+v", dst)
	}
	dst = mergeOccurrence(dst, occurrence{ref: "chats/b", day: "2024-05-02", eraWeight: 0.5})
	if len(dst) != 2 {
		t.Fatalf("a distinct (ref,day) must append: %+v", dst)
	}
}

// P0-2: tally and tallyWithLeaves dedup the same (ref, day) seen through two members with
// different epoch weights instead of counting it twice (which would inflate the For weight).
func TestH4P02TallyCrossMemberOccurrenceDedup(t *testing.T) {
	sharedHist := &entry.Entry{ID: "m-hist", Grain: entry.Action, Origin: entry.Behavior,
		Evidence: []entry.Evidence{h4HistEv("chats/shared", "2024-05-01")}}
	sharedCur := &entry.Entry{ID: "m-cur", Grain: entry.Action, Origin: entry.Behavior,
		Evidence: []entry.Evidence{h4CurEv("chats/shared", "2024-05-01")}}
	cls := &entry.Entry{ID: "cls-lineage", Facet: entry.Judgement, Grain: entry.Class, Origin: entry.Behavior,
		Members: []string{sharedHist.ID, sharedCur.ID}}
	s := &store.State{Entries: map[string]*entry.Entry{
		cls.ID: cls, sharedHist.ID: sharedHist, sharedCur.ID: sharedCur,
	}}
	t1 := tally(s, cls)
	if len(t1.For) != 1 {
		t.Fatalf("tally For = %d occurrences %+v, want 1 deduped (ref,day)", len(t1.For), t1.For)
	}
	if t1.For[0].eraWeight != 1 {
		t.Fatalf("merged weight = %v, want max 1.0", t1.For[0].eraWeight)
	}
	if w, days := eraWeightedFor(t1); w != 1.0 || len(days) != 1 || days[0] != "2024-05-01" {
		t.Fatalf("weighted=(%v,%v), want (1.0,[2024-05-01])", w, days)
	}

	// Streaming leaf path: members exist only as compact cold leaves.
	leafCls := &entry.Entry{ID: "cls-leaf", Facet: entry.Judgement, Grain: entry.Class, Origin: entry.Behavior,
		Members: []string{sharedHist.ID, sharedCur.ID}}
	sLeaf := &store.State{Entries: map[string]*entry.Entry{leafCls.ID: leafCls}}
	leaves := map[string]*tallyLeaf{
		sharedHist.ID: makeTallyLeaf(sharedHist),
		sharedCur.ID:  makeTallyLeaf(sharedCur),
	}
	t2 := tallyWithLeaves(sLeaf, leaves, leafCls)
	if len(t2.For) != 1 || t2.For[0].eraWeight != 1 {
		t.Fatalf("tallyWithLeaves For = %+v, want one max-weight occurrence", t2.For)
	}
}

// P0-2: a Class with empty own evidence whose members are all historical is capped and
// flagged; adding two real-time members on two active days wakes it (flag removed and it
// promotes under the normal count rule).
func TestH4P02PureHistoryClassLineageCapAndWake(t *testing.T) {
	c := h4Curator(t)
	c.St.Lock()
	defer c.St.Unlock()
	s := c.St.S
	s.ActiveDays = h4LiveDays()

	m1 := &entry.Entry{ID: "cls-m1", Facet: entry.Judgement, Grain: entry.Action, Origin: entry.Behavior,
		Status: entry.Candidate, First: "2024-01-01", Last: "2024-01-01",
		Evidence: []entry.Evidence{h4HistEv("chats/cm1", "2024-01-01")}}
	m2 := &entry.Entry{ID: "cls-m2", Facet: entry.Judgement, Grain: entry.Action, Origin: entry.Behavior,
		Status: entry.Candidate, First: "2024-02-01", Last: "2024-02-01",
		Evidence: []entry.Evidence{h4HistEv("chats/cm2", "2024-02-01")}}
	cls := &entry.Entry{ID: "cls-hist", Facet: entry.Judgement, Grain: entry.Class, Origin: entry.Behavior,
		Status: entry.Stable, Members: []string{m1.ID, m2.ID}}
	s.Entries = map[string]*entry.Entry{cls.ID: cls, m1.ID: m1, m2.ID: m2}

	run1 := &store.Run{ID: "h4-p02-seal", Counts: map[string]int{}}
	c.St.BeginEventBatch()
	c.settleSubset(h4Today, run1, nil)
	if err := c.St.EndEventBatch(); err != nil {
		t.Fatal(err)
	}
	if cls.Status != entry.Candidate {
		t.Fatalf("pure-history class status = %s, want candidate", cls.Status)
	}
	if !slices.Contains(cls.Flags, entry.FlagEraClosed) {
		t.Fatalf("pure-history class missing era_closed flag: %v", cls.Flags)
	}
	for _, m := range []*entry.Entry{m1, m2} {
		if m.Status != entry.Candidate || !slices.Contains(m.Flags, entry.FlagEraClosed) {
			t.Fatalf("historical member %s not sealed: status=%s flags=%v", m.ID, m.Status, m.Flags)
		}
	}
	if run1.Counts["era_closed_sealed"] < 3 {
		t.Fatalf("era_closed_sealed = %d, want >= 3 (class + 2 members)", run1.Counts["era_closed_sealed"])
	}

	// Wake with two real-time members on two active days.
	m3 := &entry.Entry{ID: "cls-m3", Facet: entry.Judgement, Grain: entry.Action, Origin: entry.Behavior,
		Status: entry.Candidate, First: "2026-11-20", Last: "2026-11-20",
		Evidence: []entry.Evidence{h4CurEv("chats/cm3", "2026-11-20")}}
	m4 := &entry.Entry{ID: "cls-m4", Facet: entry.Judgement, Grain: entry.Action, Origin: entry.Behavior,
		Status: entry.Candidate, First: "2026-11-21", Last: "2026-11-21",
		Evidence: []entry.Evidence{h4CurEv("chats/cm4", "2026-11-21")}}
	s.Entries[m3.ID] = m3
	s.Entries[m4.ID] = m4
	cls.Members = []string{m1.ID, m2.ID, m3.ID, m4.ID}

	run2 := &store.Run{ID: "h4-p02-wake", Counts: map[string]int{}}
	c.St.BeginEventBatch()
	c.settleSubset(h4Today, run2, nil)
	if err := c.St.EndEventBatch(); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(cls.Flags, entry.FlagEraClosed) {
		t.Fatalf("woken class still carries era_closed: %v", cls.Flags)
	}
	if cls.Status != entry.Stable {
		t.Fatalf("woken class status = %s, want stable", cls.Status)
	}
	if run2.Counts["era_closed_woken"] != 1 {
		t.Fatalf("era_closed_woken = %d, want 1 (the class)", run2.Counts["era_closed_woken"])
	}
}

// P0-5: proposeLedgerAction must not create a Tier 2 proposal for an era_closed entry.
func TestH4P05ProposeLedgerActionRejectsEraClosed(t *testing.T) {
	c := h4Curator(t)
	era := &entry.Entry{
		ID: "h4-ledger-era", Facet: entry.Interaction, Grain: entry.Action, Origin: entry.Behavior,
		Evidence: []entry.Evidence{h4HistEv("chats/le1", "2024-01-01")},
	}
	c.St.S.Entries[era.ID] = era
	rp := ledger.RuleProposal{RuleID: "rule-h4-1", Kind: ledger.PropGuardrailNew, Day: "2024-01-01"}
	if got := c.proposeLedgerAction(rp, era); got != "" {
		t.Fatalf("era_closed entry must not produce a ledger proposal, got %q", got)
	}
	// The basic nil/empty guard still short-circuits before any era logic.
	if got := c.proposeLedgerAction(ledger.RuleProposal{Kind: ledger.PropGuardrailNew}, era); got != "" {
		t.Fatalf("empty RuleID must return empty, got %q", got)
	}
}
