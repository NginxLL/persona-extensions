// Package provenance owns the single derivation of a unit's birth-context
// provenance (which system/space/workspace/session a piece of material was
// spoken in) shared by the live daily extraction lane (internal/curate) and
// the historical lane (internal/history). There must be only one ref-prefix
// -> source-code table and one normalization of the session class; channels
// differ only in how they fetch the source metadata (in-memory Unit.Meta vs
// the KB reader adapter), not in the value rules.
package provenance

import (
	"slices"
	"strings"

	"github.com/nwverse/persona-extensions/extensions/enkeep-memory/internal/entry"
	"github.com/nwverse/persona-extensions/extensions/enkeep-memory/internal/schema"
)

// SystemCodeStrict maps a unit reference (the curate-style "<kind>/<id>" or a
// bare KB chat id) to the entry source code (entry.Src*). It is the ONE
// prefix table for provenance values. Unlike the legacy curate.unitCode
// fallback, it never guesses for a slashed reference with an unknown kind
// prefix: that returns "". An empty reference returns "". A bare id (no slash)
// is a KB chat id under the queue identity convention, so it is normalized to
// "chats/<id>" before the table (which also lets the "chats/persona-" special
// case classify a bare persona chat as S1); ordinary bare ids map to S8. The
// caller that needs the historical loose default may apply its own fallback;
// provenance blocks omit the system when this returns "".
func SystemCodeStrict(ref, kind string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return ""
	}
	lookup := ref
	if !strings.Contains(ref, "/") {
		lookup = "chats/" + ref // bare KB chat id (QueueItem.Chat identity)
	}
	switch {
	case strings.HasPrefix(lookup, "chats/persona-"):
		return entry.SrcAssistant // S1: the user's chats with the assistant
	case strings.HasPrefix(lookup, "agents/"):
		return entry.SrcAgent // S3: other agents' sessions
	case strings.HasPrefix(lookup, "segments/") || strings.TrimSpace(kind) == "segments":
		return entry.SrcTools // S4: dug tool/segment sessions
	case strings.HasPrefix(lookup, "asks/"):
		return entry.SrcAsk // S2: ask_user interactions
	case strings.HasPrefix(lookup, "todos/"):
		return entry.SrcTodo // S5: to-dos and their decisions
	case strings.HasPrefix(lookup, "about/"):
		return entry.SrcAbout // S7: the user's about-me notes
	case strings.HasPrefix(lookup, "memory/"):
		return entry.SrcMemory // S6: the assistant's hand-written memory
	case strings.HasPrefix(lookup, "recordings/"):
		return entry.SrcRecording // S11: recordings and minutes
	case strings.HasPrefix(lookup, "ledger/"):
		return entry.SrcLedger // S12: structured ledger entries
	case strings.HasPrefix(lookup, "chats/"):
		return entry.SrcChat // S8: connected message sources
	}
	return "" // slashed reference with an unknown kind prefix: strict, no guess
}

// SplitRef splits a possibly-prefixed queue/unit reference into its KB entity
// kind and id. A bare id is a "chats" entity.
func SplitRef(ref string) (kind, id string) {
	ref = strings.TrimSpace(ref)
	if k, id, ok := strings.Cut(ref, "/"); ok && k != "" && id != "" {
		return k, id
	}
	return "chats", ref
}

// TagValue returns the trimmed value of the first tag carrying prefix.
func TagValue(tags []string, prefix string) string {
	for _, t := range tags {
		if v, ok := strings.CutPrefix(t, prefix); ok {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// HasTag reports whether tags contain want exactly.
func HasTag(tags []string, want string) bool {
	return slices.Contains(tags, want)
}

// SessionClass derives the deterministic interaction class from the
// persisted metadata available to a channel that does not run the full
// line-heuristic classifier (the historical lane): an explicit valid
// `session_class:` tag wins (normalized through entry.ParseSessionClass, so
// uppercase/invalid values are rejected), then the structural ref/kind
// defaults — a by_persona tag marks a dispatched task, a segments ref/kind
// is a coding agent, and an untagged S1 assistant chat is a direct human
// conversation (a `session_class:scheduled` tag already wins above). S3 agent
// sessions without a class tag return ""; the rich curate classifier owns the
// line/state-based refinement for the live evidence stamps.
func SessionClass(ref, kind string, tags []string) entry.SessionClass {
	if raw := TagValue(tags, "session_class:"); raw != "" {
		if cls, ok := entry.ParseSessionClass(raw); ok {
			return cls
		}
	}
	if HasTag(tags, "by_persona") {
		return entry.SessionDispatchedTask
	}
	switch SystemCodeStrict(ref, kind) {
	case entry.SrcTools:
		return entry.SessionCodingAgent
	case entry.SrcAssistant:
		return entry.SessionDirectHuman
	}
	return ""
}

// Input is the channel-neutral set of birth-context facts a channel can
// supply. SessionClass may be pre-derived by the channel's richer classifier
// (the live lane passes UnitSessionClass); when empty, Derive applies the
// shared metadata/ref derivation.
type Input struct {
	Ref          string
	Kind         string // kbsrc.Meta.Kind
	Space        string // kbsrc.Meta.Space
	Workspace    string // resolved workspace/project name
	Tags         []string
	SessionClass string
}

// Derive builds the optional provenance block. It returns nil when every
// dimension is empty so callers omit the block instead of persisting an empty
// object. All string values are trimmed; the session class is normalized.
func Derive(in Input) *schema.Provenance {
	sys := SystemCodeStrict(in.Ref, in.Kind)
	space := strings.TrimSpace(in.Space)
	workspace := strings.TrimSpace(in.Workspace)
	var cls entry.SessionClass
	if strings.TrimSpace(in.SessionClass) != "" {
		if c, ok := entry.ParseSessionClass(in.SessionClass); ok {
			cls = c
		}
	} else {
		cls = SessionClass(in.Ref, in.Kind, in.Tags)
	}
	if sys == "" && space == "" && workspace == "" && cls == "" {
		return nil
	}
	return &schema.Provenance{
		System:       sys,
		Space:        space,
		Workspace:    workspace,
		SessionClass: string(cls),
	}
}
