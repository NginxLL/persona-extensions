package curate

import (
	"slices"

	"github.com/nwverse/persona-extensions/extensions/enkeep-memory/internal/entry"
	"github.com/nwverse/persona-extensions/extensions/enkeep-memory/internal/norm"
	"github.com/nwverse/persona-extensions/extensions/enkeep-memory/internal/schema"
)

// scopeDefaultedTimeWords are GENERIC time/frequency words that may appear in a
// model's scope field when it meant "from now on" rather than naming a place.
// They are matched against the same canonical form (norm.Q) used by
// globalScope, so no second normalization is introduced. Only generic words
// belong here — no place names and no quantifiers such as "all" (which reads
// as an explicit cross-place global and therefore keeps the marker false).
var scopeDefaultedTimeWords = []string{
	"always", "lasting", "forever", "perpetually",
	"以后", "长期", "长久", "一直", "永远", "向来", "从来", "每次", "每当", "长期以来",
}

// scopeDefaultedAtBirth reports whether a freshly built entry's global scope is
// the deterministic code default because a daily/21+ answer did not state a
// place: the model scope is empty or contains only time words. Answers of older
// prompt versions never set the transition marker, so replaying a daily/20
// answer reproduces the pre-E2 entries byte-for-byte (the field is
// omitempty and stays false).
func scopeDefaultedAtBirth(promptVer, modelScope string) bool {
	if !schema.DailyAtLeast(promptVer, 21) {
		return false
	}
	q := norm.Q(modelScope)
	if q == "" {
		return true
	}
	for _, w := range scopeDefaultedTimeWords {
		if q == norm.Q(w) {
			return true
		}
	}
	return false
}

// ScopeParty is one contributor to a merged entry's scopes: its PRE-merge
// scope list and whether its global was default-filled.
type ScopeParty struct {
	Scopes    []entry.Scope
	Defaulted bool
}

func hasGlobalScope(scopes []entry.Scope) bool {
	return slices.ContainsFunc(scopes, func(s entry.Scope) bool { return s.Kind == entry.ScopeGlobal })
}

// resolveScopeDefaulted computes the transition marker for a merged entry per
// the RE2-1 rule. If the union result contains a global, the marker is true
// only when EVERY party whose pre-merge scopes contain a global had the
// default marker; any explicit global contributor (marker false/absent,
// including every pre-E2 entry, which is treated as explicit) makes it false.
// A union without a global is always false. The scope union itself is computed
// elsewhere and its bytes are unchanged by this marker.
func resolveScopeDefaulted(merged []entry.Scope, parties ...ScopeParty) bool {
	if !hasGlobalScope(merged) {
		return false
	}
	globalContributors := 0
	for _, p := range parties {
		if hasGlobalScope(p.Scopes) {
			globalContributors++
			if !p.Defaulted {
				return false // an explicit global contributor (incl. pre-E2 entries)
			}
		}
	}
	// No party contributed a global (defensive: merged/party mismatch) -> do not
	// claim the default marker without evidence.
	return globalContributors > 0
}
