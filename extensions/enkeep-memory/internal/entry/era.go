package entry

import (
	"slices"
	"strings"
)

// Historical-epoch labels for the History Lane lifecycle (History Lane design
// §5.6/§5.7, PR-H4).
//
// Evidence.Era is stamped by the H3 executor when it ingests a queued (chat, day) pair:
// evidence dated strictly before the configured history_horizon gets EraHistory;
// everything else gets EraCurrent. The empty string is the legacy value carried by every
// state.json written before H4 and is deliberately equivalent to EraCurrent, so the new
// field is omitempty and no migration is needed.
const (
	// EraHistory marks evidence from the imported historical epoch (old KB chats). Such
	// evidence is a corroborating "past" signal: it never promotes an entry on its own and
	// is weighted 0.5 in For counts.
	EraHistory = "history"
	// EraCurrent marks real-time-era evidence (the user's active period).
	EraCurrent = "current"

	// FlagEraClosed is the entry flag marking an entry whose whole evidence base is
	// historical and which has been sealed by settlement (capped at Candidate, excluded
	// from standing/exits, placed in the cold tier). It is the entry-level counterpart of
	// overview.EraClosed ("era_closed" project lifecycle) and is removed automatically as
	// soon as real-time evidence or a user wake signal reaches the entry.
	FlagEraClosed = "era_closed"
)

// EvidenceEraWeight returns the counting weight of one evidence row in For tallies:
// historical-epoch corroboration counts half (design §5.7: currentFor + 0.5*historyFor);
// current-era and legacy (empty Era) evidence counts full.
func EvidenceEraWeight(ev Evidence) float64 {
	if ev.Era == EraHistory {
		return 0.5
	}
	return 1.0
}

// EraOf normalizes an evidence row's epoch label: only the exact EraHistory value denotes
// the historical epoch; "" and any other value are treated as current.
func EraOf(ev Evidence) string {
	if ev.Era == EraHistory {
		return EraHistory
	}
	return EraCurrent
}

// HasCurrentEvidence reports whether e carries at least one real-time-era evidence row
// (Era != EraHistory, including the legacy empty value). Any such row wakes an era-closed
// entry and lets it re-enter the normal promotion rules.
func HasCurrentEvidence(e *Entry) bool {
	if e == nil {
		return false
	}
	return slices.ContainsFunc(e.Evidence, func(ev Evidence) bool {
		return ev.Era != EraHistory
	})
}

// HasUserRightVerdict reports whether the LATEST user verdict on e is "right". A manual
// confirmation is a wake signal: the user has endorsed the content in the present. An earlier
// "right" that was later overridden by a user "wrong" or "unsure" must NOT keep waking the
// entry (aligned with curate.userConfirmed, which reads the newest user verdict).
func HasUserRightVerdict(e *Entry) bool {
	if e == nil {
		return false
	}
	for i := len(e.Verdicts) - 1; i >= 0; i-- {
		v := e.Verdicts[i]
		if v.By == "user" {
			return strings.EqualFold(strings.TrimSpace(v.Mark), "right")
		}
	}
	return false
}

// HistoryOnly reports whether e is built exclusively from historical-epoch evidence and
// carries no user-sovereign wake signal.
//
// The exclusions are the T0/user-owned paths that must never be epoch-sealed even if their
// stored evidence happens to carry the history label: a pinned entry, a SelfReport
// ("about me") or FromOnboarding answer, a user-confirmed Seed, or a manual "right" verdict.
// An entry with no evidence is never HistoryOnly (counts/legacy entries settle normally).
func HistoryOnly(e *Entry) bool {
	if e == nil || len(e.Evidence) == 0 {
		return false
	}
	if e.Pinned {
		return false
	}
	if e.Origin == SelfReport || e.Origin == FromOnboarding {
		return false
	}
	if e.Origin == Seed && strings.EqualFold(strings.TrimSpace(e.TrustLevel), SeedTrustUserConfirmed) {
		return false
	}
	if HasUserRightVerdict(e) {
		return false
	}
	for _, ev := range e.Evidence {
		if ev.Era != EraHistory {
			return false
		}
	}
	return true
}

// IsEraClosed reports whether e is under the epoch-sealed lifecycle: either its evidence is
// entirely historical (HistoryOnly), or it already carries FlagEraClosed and has not been
// woken by real-time evidence, a pin, or a manual "right" verdict.
//
// Settlement maintains the flag from this predicate: sealing adds FlagEraClosed to
// HistoryOnly entries; a wake-up makes the predicate false and the flag is removed.
// Consumers (export/portrait exits, proposal and commitment paths, cold tiering, Focus
// ranking inputs) key off this single predicate instead of writing their own era patches.
func IsEraClosed(e *Entry) bool {
	if e == nil {
		return false
	}
	if HistoryOnly(e) {
		return true
	}
	if slices.Contains(e.Flags, FlagEraClosed) &&
		!HasCurrentEvidence(e) && !e.Pinned && !HasUserRightVerdict(e) {
		return true
	}
	return false
}

// EarliestEvidenceDay returns the earliest YYYY-MM-DD evidence day on e (empty when no
// evidence carries a day). Used to anchor historical world facts with a time anchor
// (ValidFrom / "as of YYYY-MM") per design §5.7.
func EarliestEvidenceDay(e *Entry) string {
	if e == nil {
		return ""
	}
	earliest := ""
	for _, ev := range e.Evidence {
		d := strings.TrimSpace(ev.Day)
		if len(d) < 10 {
			continue
		}
		d = d[:10]
		if earliest == "" || d < earliest {
			earliest = d
		}
	}
	return earliest
}
