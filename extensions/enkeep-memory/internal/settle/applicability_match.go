package settle

import (
	"sort"
	"strings"

	"github.com/nwverse/persona-extensions/extensions/enkeep-memory/internal/entry"
)

// ActorRole is the "who is doing" value of the actor dimension (design 3.2):
// the main conversation, a direction supervisor, a dispatched worker
// assistant, or a background/scheduled session.
type ActorRole string

const (
	// ActorMain is the user's main conversation (the top layer of the place
	// line for the where dimension as well).
	ActorMain ActorRole = "main"
	// ActorLeader is a direction/supervisor session bound to a direction.
	ActorLeader ActorRole = "leader"
	// ActorWorker is a dispatched or coding assistant doing a task.
	ActorWorker ActorRole = "worker"
	// ActorBackground is a scheduled, patrol or batch session.
	ActorBackground ActorRole = "background"
)

// SessionFacts are the deterministic facts of the session at assembly time.
// The caller (the future Hub/extension wiring) supplies them from the session
// context; this package never discovers them itself.
type SessionFacts struct {
	// Place is the current session's coordinate path on the place line.
	Place Place `json:"place"`
	// MainConversation marks the user's main dialogue. Per design 3.2 it is
	// treated as the top layer of its own system line: it carries every
	// same-system place constraint (each project rule keeps its own name).
	MainConversation bool `json:"main_conversation,omitempty"`
	// Actor is who is doing in the current session.
	Actor ActorRole `json:"actor,omitempty"`
	// Now is the deterministic current moment at one of the locked
	// precisions: "YYYY", "YYYY-MM" or "YYYY-MM-DD".
	Now string `json:"now"`
}

// HideReason is the machine-readable reason a MatchResult is not shown.
type HideReason string

const (
	// HidePlaceMismatch is a positive place constraint with no line match.
	HidePlaceMismatch HideReason = "place_mismatch"
	// HidePlaceCorrected hits an active "not applicable here" correction.
	HidePlaceCorrected HideReason = "place_corrected"
	// HideActorMismatch is an actor constraint that excludes the current actor.
	HideActorMismatch HideReason = "actor_mismatch"
	// HideActorCorrected hits an active actor exclusion correction.
	HideActorCorrected HideReason = "actor_corrected"
	// HideExpired is a time bound (date interval or resolved to-do close).
	HideExpired HideReason = "expired"
)

// MatchResult is the pure matching outcome for one entry against one session.
// When Shown is false Reason carries the fixed-precedence exclusion cause and
// Detail a deterministic English explanation for audits/tests. When Shown is
// true Cite says whether the assembly line must append the provenance tail
// (mandated for the unstated-reach case) and CitationNote is the deterministic
// rendering of Citations; Citations are always returned for the assembly layer
// to render localized provenance itself.
type MatchResult struct {
	Shown        bool       `json:"shown"`
	Reason       HideReason `json:"reason,omitempty"`
	Detail       string     `json:"detail,omitempty"`
	Cite         bool       `json:"cite"`
	CitationNote string     `json:"citation_note,omitempty"`
	Citations    []Citation `json:"citations"`
}

// Match checks the three computed readings against the current session facts
// (design 3.2). The rule is evidence-only:
//
//   - a positive place constraint matches when the current place and the
//     constraint node are on the same line with one an ancestor of the other;
//     the main conversation is the top layer of its system and matches every
//     same-system constraint; two systems never share an ancestor;
//   - an active correction "not applicable at X" excludes X and its
//     descendants (a correction at one project does not remove the entry from
//     the main dialogue);
//   - an actor constraint excludes every actor outside its set; actor
//     corrections are hard exclusions;
//   - the time interval uses the locked half-open Valid primitive; a resolved
//     to-do close date is an exclusive end; an unresolved to-do reference
//     does not expire;
//   - an unstated dimension never excludes; an unstated place additionally
//     yields the line-tail citation.
//
// The first failed dimension in the fixed order place-correction,
// place-constraint, actor-correction, actor-constraint, time is reported.
func Match(a Applicability, f SessionFacts) MatchResult {
	r := MatchResult{Shown: true, Citations: a.Citations}
	if r.Citations == nil {
		r.Citations = []Citation{}
	}

	if a.Place.ExcludeAll {
		return hiddenResult(r, HidePlaceCorrected,
			"corrected as not applicable at every place")
	}
	for _, x := range a.Place.NotApplicableAt {
		if exclusionMatches(x, f.Place) {
			return hiddenResult(r, HidePlaceCorrected,
				"corrected as not applicable at "+placeLabel(x))
		}
	}
	// A limited reading always carries at least one binding node from
	// ComputeApplicability; the length guard keeps a degenerate projection
	// from excluding every session without a concrete mismatch node.
	if a.Place.Value == TriLimited && len(a.Place.LimitedTo) > 0 {
		matched := false
		for _, c := range a.Place.LimitedTo {
			if constraintMatches(c, f) {
				matched = true
				break
			}
		}
		if !matched {
			return hiddenResult(r, HidePlaceMismatch,
				"current place "+placeLabel(f.Place)+" is not on the entry's limited place line")
		}
	}

	if a.Actor.ExcludeAll {
		return hiddenResult(r, HideActorCorrected,
			"corrected as not applicable for every actor")
	}
	if f.Actor != "" && roleIn(f.Actor, a.Actor.Excluded) {
		return hiddenResult(r, HideActorCorrected,
			"corrected as not applicable for actor "+string(f.Actor))
	}
	if a.Actor.Value == TriLimited && len(a.Actor.LimitedTo) > 0 && !roleIn(f.Actor, a.Actor.LimitedTo) {
		return hiddenResult(r, HideActorMismatch,
			"current actor "+actorLabel(f.Actor)+" is outside the limited actors ["+rolesLabel(a.Actor.LimitedTo)+"]")
	}

	if active, why := timeDimensionActive(a.Time, f.Now); !active {
		return hiddenResult(r, HideExpired, why)
	}

	// Design 3.4: when the place reach was never stated, the line carries the
	// complete condition and a tail note saying where the entry came from.
	if a.Place.Value == TriUnstated && len(a.Citations) > 0 {
		r.Cite = true
		r.CitationNote = RenderCitationNote(a.Citations)
	}
	return r
}

func hiddenResult(r MatchResult, reason HideReason, detail string) MatchResult {
	r.Shown = false
	r.Reason = reason
	r.Detail = detail
	r.Cite = false
	r.CitationNote = ""
	return r
}

// placeCoords returns the four normalized line coordinates in level order.
func placeCoords(p Place) [4]string {
	return [4]string{normCoord(p.System), normCoord(p.Space), normCoord(p.Project), normCoord(p.Task)}
}

// sameLine reports whether two place coordinates lie on one wide-to-narrow
// line: at every level where both sides name a coordinate, they must agree.
func sameLine(a, b Place) bool {
	ca, cb := placeCoords(a), placeCoords(b)
	for i := 0; i < 4; i++ {
		if ca[i] != "" && cb[i] != "" && ca[i] != cb[i] {
			return false
		}
	}
	return true
}

// ancestorOrEqual reports whether a is an ancestor of or equal to b: every
// coordinate a names must be named identically by b. Coordinates b names that
// a omits are the narrower levels.
func ancestorOrEqual(a, b Place) bool {
	ca, cb := placeCoords(a), placeCoords(b)
	for i := 0; i < 4; i++ {
		if ca[i] != "" && ca[i] != cb[i] {
			return false
		}
	}
	return true
}

// constraintMatches applies design 3.2's line rule to one positive binding
// node c against the current session facts f.
func constraintMatches(c Place, f SessionFacts) bool {
	if !sameLine(c, f.Place) {
		return false
	}
	// The main conversation is the top layer of its system line. sameLine
	// already rejects a system disagreement, so a same-system constraint at
	// any narrower level matches the main dialogue.
	if f.MainConversation {
		return true
	}
	return ancestorOrEqual(c, f.Place) || ancestorOrEqual(f.Place, c)
}

// exclusionMatches applies a correction target x: the corrected node and its
// descendants are excluded. Unlike positive constraints, the main dialogue is
// not treated as a descendant of a narrower corrected node, so correcting one
// project does not silence the entry in the main conversation.
func exclusionMatches(x, s Place) bool {
	return sameLine(x, s) && ancestorOrEqual(x, s)
}

// timeDimensionActive evaluates the time reading at now. The date interval
// reuses settle.Valid (half-open, precision-aware); the to-do reference adds
// its resolved close date as another exclusive end. An unresolved reference
// is an open end.
func timeDimensionActive(t TimeApplicability, now string) (bool, string) {
	tp := TimePoint(strings.TrimSpace(now))
	if t.Vt != nil && !Valid(t.Vt, tp) {
		return false, "the entry's valid-time interval does not cover " + string(tp)
	}
	if t.TodoEnd != nil {
		if resolved := strings.TrimSpace(t.TodoEnd.ResolvedAt); resolved != "" {
			prec := precisionRank(entry.VTPrecDay, resolved, string(tp))
			if compareDateKeys(string(tp), resolved, prec) >= 0 {
				return false, "the referenced to-do " + t.TodoEnd.TodoID + " closed on " + resolved
			}
		}
	}
	return true, ""
}

// RenderCitationNote renders the deterministic English line-tail provenance
// note from citations. It deduplicates identical coordinate paths and sorts
// the rendered parts; the structured Citations remain the source of truth for
// localized rendering by the assembly layer.
func RenderCitationNote(cs []Citation) string {
	parts := make([]string, 0, len(cs))
	seen := map[string]bool{}
	for _, c := range cs {
		fields := make([]string, 0, 6)
		if c.System != "" {
			fields = append(fields, c.System)
		} else {
			fields = append(fields, SystemUnknown)
		}
		if c.Place.Space != "" {
			fields = append(fields, c.Place.Space)
		}
		if c.Place.Project != "" {
			fields = append(fields, c.Place.Project)
		}
		if c.Day != "" {
			fields = append(fields, c.Day)
		}
		if c.Ref != "" {
			fields = append(fields, c.Ref)
		}
		s := strings.Join(fields, " / ")
		if seen[s] {
			continue
		}
		seen[s] = true
		parts = append(parts, s)
	}
	sort.Strings(parts)
	if len(parts) == 0 {
		return ""
	}
	return "(" + strings.Join(parts, "; ") + ")"
}

func roleIn(r ActorRole, set []ActorRole) bool {
	for _, x := range set {
		if x == r {
			return true
		}
	}
	return false
}

func actorLabel(r ActorRole) string {
	if strings.TrimSpace(string(r)) == "" {
		return "unspecified"
	}
	return string(r)
}

func rolesLabel(rs []ActorRole) string {
	parts := make([]string, 0, len(rs))
	for _, r := range rs {
		parts = append(parts, string(r))
	}
	return strings.Join(parts, ",")
}

func placeLabel(p Place) string {
	parts := make([]string, 0, 4)
	if p.System != "" {
		parts = append(parts, "system="+p.System)
	}
	if p.Space != "" {
		parts = append(parts, "space="+p.Space)
	}
	if p.Project != "" {
		parts = append(parts, "project="+p.Project)
	}
	if p.Task != "" {
		parts = append(parts, "task="+p.Task)
	}
	if len(parts) == 0 {
		return "root"
	}
	return strings.Join(parts, ", ")
}
