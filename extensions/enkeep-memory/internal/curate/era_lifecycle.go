package curate

import (
	"slices"
	"strings"

	"github.com/nwverse/persona-extensions/extensions/enkeep-memory/internal/entry"
	"github.com/nwverse/persona-extensions/extensions/enkeep-memory/internal/store"
)

// PR-H4 epoch lifecycle helpers (design §5.6/§5.7). The entry package owns the pure era
// predicates; this file holds the curate-side write-back reconciliation and the six-face
// admission contract that the H3 History Lane executor calls before creating entries from
// historical units.

// reconcileEraFlag aligns entry.FlagEraClosed with the settlement seal decision `sealed`
// (computed by eraSealedForSettle from the entry and its tally, including the all-history
// Class/Abstract lineage case) and records the flag delta on patch (creating one when nil).
// The caller must hold the store lock and must have replaced e through c.mutateEntry when a
// CoW clone is required; the flag slice is mutated in place on the resolved pointer. It
// returns the (possibly new) patch.
//
// Sealing also clears a pre-existing flagAskedDormant: an era-closed entry must never carry
// the weekly "does this still hold" ask, and report.go never lists an era-closed entry. The
// asked_dormant deletion is only recorded when the flag was actually present (no spurious
// FlagsDel events for freshly sealed entries).
func reconcileEraFlag(e *entry.Entry, patch *entry.EventPatch, sealed bool) *entry.EventPatch {
	if e == nil {
		return patch
	}
	hasEraFlag := slices.Contains(e.Flags, entry.FlagEraClosed)
	hadAsked := slices.Contains(e.Flags, flagAskedDormant)
	if sealed && !hasEraFlag {
		e.Flags = appendFlag(e.Flags, entry.FlagEraClosed)
		if hadAsked {
			e.Flags = deleteFuncNil(e.Flags, func(f string) bool { return f == flagAskedDormant })
		}
		if patch == nil {
			patch = &entry.EventPatch{}
		}
		patch.FlagsAdd = append(patch.FlagsAdd, entry.FlagEraClosed)
		if hadAsked && !slices.Contains(patch.FlagsDel, flagAskedDormant) {
			patch.FlagsDel = append(patch.FlagsDel, flagAskedDormant)
		}
		return patch
	}
	if !sealed && hasEraFlag {
		e.Flags = deleteFuncNil(e.Flags, func(f string) bool { return f == entry.FlagEraClosed })
		if patch == nil {
			patch = &entry.EventPatch{}
		}
		patch.FlagsDel = append(patch.FlagsDel, entry.FlagEraClosed)
	}
	return patch
}

// HistoryEntryAdmitted is the §5.7 six-face admission guard for a NEW entry produced from a
// historical-era unit (the H3 executor calls it after extraction, before c.Observe/create):
//
//   - interaction (①) and tools (②): historical chats contain no AI-collaboration or
//     tool-use evidence, so purely historical evidence must never create these entries;
//   - judgement (③) / workflow (④): allowed only as capped historical hypotheses/corroboration
//     (Settle caps HistoryOnly entries at Candidate; mixed entries join normal promotion with
//     the 0.5 history weight);
//   - world (⑤): allowed with a time anchor (ApplyHistoryTimeAnchor) and never enters standing;
//   - people (⑤′): the main historical value — person cards stay readable on the private
//     dual channel with a past-era marker;
//   - persona (⑥): allowed into the experience/timeline context only; current identity fields
//     are protected by the portrait exits filter.
//
// Entries that already carry any current-era evidence are mixed and follow the normal rules;
// this guard only restricts entries whose evidence is purely historical.
func HistoryEntryAdmitted(f entry.Facet, e *entry.Entry) bool {
	if e == nil {
		return false
	}
	if !entry.HistoryOnly(e) {
		return true
	}
	switch f {
	case entry.Interaction, entry.Tools:
		return false
	case entry.Judgement, entry.Workflow, entry.World, entry.People, entry.Persona:
		return true
	default:
		return false
	}
}

// ApplyHistoryTimeAnchor gives a purely historical world fact its required time anchor
// (design §5.7: facts carry "as of YYYY-MM" / ValidFrom or the evidence day). It sets
// ValidFrom to the earliest evidence day when absent; it never rewrites the model text (the
// extraction prompt/H3 may additionally prefix an "as of YYYY-MM" phrase). Returns the anchor
// month ("YYYY-MM") for prompt/card labeling, or "" when no day is available.
func ApplyHistoryTimeAnchor(e *entry.Entry) string {
	if e == nil {
		return ""
	}
	day := entry.EarliestEvidenceDay(e)
	if day == "" {
		return ""
	}
	if strings.TrimSpace(e.ValidFrom) == "" {
		e.ValidFrom = day
	}
	if len(day) >= 7 {
		return day[:7]
	}
	return ""
}

// realtimeSeenDays returns the distinct days on which e was seen from REAL-TIME evidence
// only: days contributed solely by era=history rows are excluded so the global ActiveDays
// and quietDays measure only the user's live active days (design §5.7). A (ref, day) with
// any current-era row is kept. The returned days are unsorted; callers insert as needed.
func realtimeSeenDays(e *entry.Entry) []string {
	if e == nil {
		return nil
	}
	seen := map[string]bool{}
	for _, ev := range e.Evidence {
		if ev.Era == entry.EraHistory {
			continue
		}
		d := strings.TrimSpace(ev.Day)
		if len(d) != 10 {
			continue
		}
		seen[d] = true
	}
	out := make([]string, 0, len(seen))
	for d := range seen {
		out = append(out, d)
	}
	return out
}

// noteActiveDaysFromEntry adds the entry's real-time appearance days up to day into the
// state's sorted ActiveDays slice, skipping days that only historical evidence contributes.
// It is the era-aware core shared by the hot and streaming cold noteActiveDays paths.
func noteActiveDaysFromEntry(s *store.State, e *entry.Entry, day string, add func(string)) {
	if s == nil || e == nil || e.Grain != entry.Action || e.First > day {
		return
	}
	for _, d := range realtimeSeenDays(e) {
		if d <= day {
			add(d)
		}
	}
}
