package curate

import (
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"

	"github.com/nwverse/persona-extensions/extensions/enkeep-memory/internal/entry"
	"github.com/nwverse/persona-extensions/extensions/enkeep-memory/internal/store"
)

// Thresholds that adapt to the user's amount of data (design 4.4). Every one counts chances (times the kind of
// situation came up) and active days (days with any source data for this user), never calendar time, so a user who
// works with Persona one day a week is not held back by the calendar and a heavy user does not take chance for habit.
// The quality gates (the abstract gate, 5.3) and the gates that widen what is decided for the user do not adapt.
const (
	recentActiveDays       = 20   // the window counter-examples are looked for in ("the last 4 weeks" before)
	shiftingShare          = 0.25 // of the chances in that window that went against an entry: it is shifting
	dormantActiveDays      = 90   // quiet this many active days: dormant for one-off / transient entries (matches ruleDormantDays)
	dormantEstablishedDays = 180  // quiet this many active days: dormant for established / durable entries
	stableMinDays          = 2    // a stable entry rests on at least this many active days
)

// StableK is how many consistent occurrences an entry needs to be stable, given n chances: 2 below 5 chances, 3 for
// 5 to 20, and 15% of the chances (at least 3) above 20.
func StableK(n int) int {
	switch {
	case n < 5:
		return 2
	case n <= 20:
		return 3
	}
	return max(3, int(math.Ceil(float64(n)*0.15)))
}

// occurrence is one (unit, day) an entry was seen in: what counts once (5.0 "one per entry, session and day").
// eraWeight is the epoch weight of that distinct occurrence (PR-H4): 1 for current-era/legacy evidence and 0.5 when
// every backing evidence row for the (ref, day) is era=history. Hand-built occurrences in tests leave it zero,
// which Settle treats as full current weight.
type occurrence struct {
	ref       string
	day       string
	eraWeight float64
}

// mergeOccurrence merges one evidence-derived occurrence into dst, keyed by (ref, day):
// the same unit-day seen through several members or evidence rows counts once and keeps the
// MAX epoch weight (a current-era row wakes an otherwise historical occurrence). Routing
// evidence occurrences through this instead of slices.Contains on the whole struct prevents
// the weighted field from splitting one (ref, day) into 0.5 and 1.0 duplicates. The
// synthetic "trimmed" sighting fill in tally is NOT routed here (it intentionally preserves
// e.Count sighting units).
func mergeOccurrence(dst []occurrence, o occurrence) []occurrence {
	for i := range dst {
		if dst[i].ref == o.ref && dst[i].day == o.day {
			if o.eraWeight > dst[i].eraWeight {
				dst[i].eraWeight = o.eraWeight
			}
			return dst
		}
	}
	return append(dst, o)
}

// eraSealedForSettle reports whether Settle must cap e at Candidate with era_closed:
//   - the entry's own evidence is purely historical with no user wake signal
//     (entry.HistoryOnly), or
//   - e is a Class/Abstract with no own evidence but its counted For occurrences all come
//     from historical members/evidence (len(t.For)>0 and no full-weight real-time day),
//     and the class itself carries no user wake signal. A real-time member makes
//     currentDays non-empty and wakes the lineage.
func eraSealedForSettle(e *entry.Entry, t Tally) bool {
	if e == nil {
		return false
	}
	if entry.HistoryOnly(e) {
		return true
	}
	if e.Grain != entry.Class && e.Grain != entry.Abstract {
		return false
	}
	if e.Pinned || e.User != nil || entry.HasUserRightVerdict(e) ||
		e.Origin == entry.SelfReport || e.Origin == entry.FromOnboarding {
		return false
	}
	if len(t.For) == 0 {
		return false
	}
	_, currentDays := eraWeightedFor(t)
	return len(currentDays) == 0
}

// Tally is what an entry's counts rest on: the occurrences of its own evidence (or its members'), and those of the
// actions that went against it.
type Tally struct {
	For     []occurrence
	Against []occurrence
	Days    []string // active days with any occurrence, for or against
	Kinds   []string
	Refs    []string
}

// recentDays are the last n active days up to today (all days with data when the state has no active days yet).
func recentDays(s *store.State, today string, n int) []string {
	days := s.ActiveDays
	i := sort.SearchStrings(days, today)
	if i < len(days) && days[i] == today {
		i++
	}
	return days[max(0, i-n):i]
}

// quietDays counts the active days after last, up to today.
func quietDays(s *store.State, last, today string) int {
	if last == "" {
		return 0
	}
	n := 0
	for _, d := range s.ActiveDays {
		if d > last && d <= today {
			n++
		}
	}
	return n
}

// Decision of the thresholds for one entry, with the reason the page and the event log show.
type Decision struct {
	Status entry.Status
	Why    string
}

// Settle decides an entry's status as of today from its tally under the v0.5 three-clock lifecycle (§2.4):
//   - Clock A (ClockGuardrail): rules, guardrails, cognitive patterns, and universal contracts NEVER transition to
//     Dormant from quiet active days alone (even after 365+ active days). They shift only on >=25% and >=3 recent
//     counter-examples (unless Pinned or hard seed).
//   - Clock B (ClockDeclaration): direct user declarations, stable portrait traits, confirmed fact/preference seeds,
//     and persistent entity facts stay awake without time-based dormancy unless they carry an explicit Expiring window
//     ("recent": 30 active days -> Dormant; "role": 90 active days -> review prompt).
//   - Clock C (ClockEphemeral): ephemeral items strictly exit active recall at 14 days and sleep at 30 days;
//     ops_runbook entries sleep at 60 days; behavioral hypotheses sleep after 90/180 active days (Rooted asks once).
//
// Retired entries and user-pinned ones keep what they have. ask says the weekly report should ask the user about it.
func Settle(s *store.State, e *entry.Entry, t Tally, today string) (d Decision, ask bool) {
	if e.Status == entry.Retired || !e.Live() && e.Status != "" {
		return Decision{e.Status, "not live"}, false
	}
	// PR-H4 epoch seal (design §5.7): an entry whose own evidence is entirely historical
	// (and which has no user wake signal), or a Class/Abstract whose member lineage is all
	// historical, is capped at Candidate under every clock and every one-shot/self/person/
	// durable shortcut, and is never asked the weekly "does this still hold" question.
	// Settlement maintains entry.FlagEraClosed from the same predicate; a later real-time
	// evidence row or a real-time member/user confirmation wakes it and the normal rules
	// below apply again.
	if eraSealedForSettle(e, t) {
		return Decision{Status: entry.Candidate, Why: "era_closed: evidence or member lineage is all from the historical epoch"}, false
	}
	clock := entry.ClockOf(e)
	recent := recentDays(s, today, recentActiveDays)
	inRecent := func(o occurrence) bool { return len(recent) == 0 || o.day >= recent[0] && o.day <= today }
	var forRecent, againstRecent int
	for _, o := range t.For {
		if inRecent(o) {
			forRecent++
		}
	}
	for _, o := range t.Against {
		if inRecent(o) {
			againstRecent++
		}
	}
	hardSeed := e.Origin == entry.Seed && e.Seed != nil && e.Seed.Hard
	minCounters := 1
	if clock == entry.ClockGuardrail {
		minCounters = 3
	}
	if againstRecent >= minCounters && float64(againstRecent) >= shiftingShare*float64(forRecent+againstRecent) && !e.Pinned && !hardSeed {
		return Decision{entry.Shifting, "recent counter-examples"}, false
	}

	// Clock C explicit calendar decay windows (v0.4/v0.5 §2.4): ephemeral 14d/30d, ops_runbook 60d.
	if clock == entry.ClockEphemeral && !e.Pinned {
		if entry.ShouldDormantEphemeral(e, today) {
			return Decision{entry.Dormant, "clock C ephemeral quiet for 30 days"}, false
		}
		if entry.ShouldDormantOpsRunbook(e, today) {
			return Decision{entry.Dormant, "clock C ops_runbook quiet for 60 days"}, false
		}
		if entry.EphemeralExpiredRecall(e, today) {
			return Decision{entry.Candidate, "clock C ephemeral exited active recall after 14 days"}, false
		}
	}

	confirmed := e.Pinned || userConfirmed(e)
	limit := dormantLimit(e, t)

	// Explicit seed expiry windows ("role": 90d review prompt; "recent": 30d dormant) take precedence over the
	// generic quiet-days fallback so a role declaration asks for review rather than sleeping silently at 90d.
	if e.Origin == entry.Seed && seedExpired(s, e, today) {
		if e.Seed != nil && e.Seed.Expiring == "role" {
			return Decision{e.Status, "clock B role declaration period reached: ask once"}, !slices.Contains(e.Flags, flagAskedDormant)
		}
		return Decision{entry.Dormant, "a seed that dates (" + e.Seed.Expiring + ") with nothing new for its period"}, false
	}

	// Clock A (ClockGuardrail) never goes dormant from quiet days alone; Clock B permanent declarations stay awake
	// unless governed by an explicit Expiring window.
	if !clock.NeverTimeDormant() {
		permanentDecl := clock == entry.ClockDeclaration && !hasExplicitExpiring(e) && isPermanentDeclaration(e, confirmed)
		if !permanentDecl && quietDays(s, e.Last, today) >= limit {
			if confirmed || e.Origin == entry.SelfReport || e.Origin == entry.FromOnboarding {
				return Decision{e.Status, "quiet, confirmed: ask once"}, !slices.Contains(e.Flags, flagAskedDormant)
			}
			// A core principle (evidence in four ISO weeks, or a lasting cross-project principle) is not said again and
			// again: quiet days alone do not put it to sleep; the user is asked once, as for a confirmed one.
			if e.Status == entry.Stable && entry.Rooted(e, tallyDays(t)) {
				return Decision{e.Status, "quiet, rooted: ask once"}, !slices.Contains(e.Flags, flagAskedDormant)
			}
			return Decision{entry.Dormant, fmt.Sprintf("quiet for %d active days", limit)}, false
		}
	}

	if e.Origin == entry.Seed {
		// A seed (design v2 §11.2 / v0.5 §2.4): user-confirmed trust-level seeds take effect immediately while legacy
		// seeds (empty TrustLevel) wait for seedMinDays corroboration.
		if strings.EqualFold(strings.TrimSpace(e.TrustLevel), entry.SeedTrustUserConfirmed) {
			return Decision{entry.Stable, "user-confirmed seed"}, false
		}
		if strings.EqualFold(strings.TrimSpace(e.TrustLevel), entry.SeedTrustHypothesis) {
			if confirmed {
				return Decision{entry.Stable, "user-confirmed historical hypothesis"}, false
			}
			return Decision{entry.Candidate, "historical hypothesis awaiting user confirmation"}, false
		}
		days := map[string]bool{}
		for _, o := range t.For {
			days[o.day] = true
		}
		if len(days) >= seedMinDays {
			return Decision{entry.Stable, "a seed borne out by the user's own records"}, false
		}
		return Decision{entry.Candidate, "a seed waiting for the user's own records"}, false
	}
	if e.Origin == entry.SelfReport || e.Origin == entry.FromOnboarding {
		return Decision{entry.Stable, "the user's own words"}, false
	}
	if e.Pinned {
		return Decision{entry.Stable, "pinned"}, false
	}
	if clock == entry.ClockGuardrail {
		if e.Status == entry.Stable {
			return Decision{entry.Stable, "clock A guardrail: never time-dormant"}, false
		}
		if (entry.IsGuardrailExempt(e) || strings.EqualFold(strings.TrimSpace(e.Type), entry.LedgerKindGuardrail)) && hasDirectSelfEvidence(e) {
			return Decision{entry.Stable, "clock A guardrail directly stated by the user"}, false
		}
	}
	if e.Grain == entry.Action && oneShot(e) {
		return Decision{entry.Stable, "proved once by a tool result or a quoted fact"}, false
	}
	if e.Grain == entry.Action && entry.SelfFact(e) {
		return Decision{entry.Stable, "a fact the user stated about themself"}, false
	}
	if e.Grain == entry.Action && entry.PersonFact(e) {
		return Decision{entry.Stable, "a fact or a promise on the person's or the user's own line"}, false
	}
	if e.Grain == entry.Action && slices.Contains(e.Flags, "durable") && slices.ContainsFunc(e.Evidence, func(x entry.Evidence) bool { return x.Who == entry.WhoSelf }) {
		return Decision{entry.Stable, "the user said it holds from now on"}, false
	}
	n := len(t.For) + len(t.Against)
	weightedFor, currentDays := eraWeightedFor(t)
	if weightedFor >= float64(StableK(n)) && againstRecent == 0 && len(currentDays) >= stableMinDays {
		return Decision{entry.Stable, "consistent often enough"}, false
	}
	return Decision{entry.Candidate, "not yet enough"}, false
}

// eraWeightedFor applies the PR-H4 epoch discount to a tally's distinct For occurrences:
// current-era (and legacy zero-weight) occurrences count 1.0, purely historical ones 0.5
// (currentFor + 0.5*historyFor, design §5.7). It also returns the sorted distinct days that
// carry at least one full-weight occurrence, so stableMinDays counts only real-time
// appearance days and a pure historical corpus can never clear the two-day gate.
func eraWeightedFor(t Tally) (weighted float64, currentDays []string) {
	days := map[string]bool{}
	for _, o := range t.For {
		w := o.eraWeight
		if w <= 0 {
			w = 1 // hand-built tallies and trimmed sightings are legacy/current
		}
		weighted += w
		if w >= 1 && o.day != "" {
			days[o.day] = true
		}
	}
	currentDays = make([]string, 0, len(days))
	for d := range days {
		currentDays = append(currentDays, d)
	}
	sort.Strings(currentDays)
	return weighted, currentDays
}

func hasExplicitExpiring(e *entry.Entry) bool {
	return e != nil && e.Seed != nil && strings.TrimSpace(e.Seed.Expiring) != ""
}

func hasDirectSelfEvidence(e *entry.Entry) bool {
	if e == nil {
		return false
	}
	for _, ev := range e.Evidence {
		if ev.Authority.IsDirectUser() || ev.Who == entry.WhoSelf {
			return true
		}
	}
	return false
}

func isPermanentDeclaration(e *entry.Entry, confirmed bool) bool {
	if e == nil {
		return false
	}
	if confirmed || e.Origin == entry.SelfReport || e.Origin == entry.FromOnboarding ||
		(e.Origin == entry.Seed && strings.EqualFold(strings.TrimSpace(e.TrustLevel), entry.SeedTrustUserConfirmed)) {
		return true
	}
	if e.MemoryClass == entry.ClassCoreProfile || e.MemoryClass == entry.ClassEntityDossier || entry.IsSkeletonPredicate(e.Predicate) {
		return true
	}
	if entry.SelfFact(e) || slices.Contains(e.Flags, "durable") {
		return true
	}
	if e.Status == entry.Stable && !e.Inferred && hasDirectSelfEvidence(e) {
		return true
	}
	return false
}

// seedMinDays: the active days of the user's own records a seed needs to be stable (design v2 §11.2: "至少 1 天佐证").
const seedMinDays = 1

// Seed periods (seed-import design §2): what the user is doing now dates after recentSeedDays active days with
// nothing new, responsibilities after roleSeedDays; lasting identity, values and guardrails never by themselves.
const (
	recentSeedDays = 30
	roleSeedDays   = 90
)

// seedExpired: a dating seed with no occurrence of its own for its period of active days since it was confirmed (or
// last seen, when later).
func seedExpired(s *store.State, e *entry.Entry, today string) bool {
	if e.Seed == nil {
		return false
	}
	n := 0
	switch e.Seed.Expiring {
	case "recent":
		n = recentSeedDays
	case "role":
		n = roleSeedDays
	default:
		return false
	}
	since := e.Seed.Confirmed
	if e.Last > since {
		since = e.Last
	}
	return since != "" && quietDays(s, since, today) >= n
}

// oneShot: an action entry that one sighting proves: a pitfall and its fix shown by the tool results (② from a dug
// segment, 5.5), or a quoted fact about the world (⑤, kept with its single-source mark, 4.4).
func oneShot(e *entry.Entry) bool {
	switch e.Facet {
	case entry.Tools:
		return slices.Contains(e.Kinds, entry.SrcTools) && e.Pitfall != "" && e.Fix != ""
	case entry.World:
		return slices.ContainsFunc(e.Evidence, func(x entry.Evidence) bool { return x.HasQuote() })
	}
	return false
}

func userConfirmed(e *entry.Entry) bool {
	for i := len(e.Verdicts) - 1; i >= 0; i-- {
		if e.Verdicts[i].By == "user" {
			return e.Verdicts[i].Mark == "right"
		}
	}
	return false
}

// dormantLimit returns how many quiet active days put e to sleep: established or durable entries (classes, abstracts,
// durable rules, self/person facts, or entries corroborated on multiple active days) stay awake for
// dormantEstablishedDays; one-off / transient entries go dormant after dormantActiveDays.
func dormantLimit(e *entry.Entry, t Tally) int {
	if e.Grain == entry.Class || e.Grain == entry.Abstract ||
		slices.Contains(e.Flags, "durable") ||
		entry.SelfFact(e) || entry.PersonFact(e) ||
		len(t.Days) >= stableMinDays || len(e.ActiveDays) >= stableMinDays {
		return dormantEstablishedDays
	}
	return dormantActiveDays
}

// flagAskedDormant: the weekly report has asked the user once whether a quiet, confirmed entry still holds.
const flagAskedDormant = "asked_dormant"

// tallyDays are the days of t's own occurrences, for entry.Rooted.
func tallyDays(t Tally) []string {
	out := make([]string, 0, len(t.For))
	for _, o := range t.For {
		out = append(out, o.day)
	}
	return out
}
