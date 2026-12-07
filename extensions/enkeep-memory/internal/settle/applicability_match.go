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
	// MainConversation marks the user's main dialogue. Per ruling R4③ the
	// main conversation is checked against the system only (its space slug,
	// e.g. a configured "main" space, does not conflict with business spaces).
	MainConversation bool `json:"main_conversation,omitempty"`
	// Actor is who is doing in the current session. Empty means the session
	// actor is unknown; an actor-limited entry is then shown with
	// ActorUnverified=true instead of being hidden (ruling R7).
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

// CiteReason values explain the citation-tail decision for a shown result.
const (
	// CiteReasonEvidencedHere means the unstated-reach entry has a UsedAt
	// place on the current session's line at the session position or above
	// it, so the locality is already evidenced and no tail note is appended.
	CiteReasonEvidencedHere = "evidenced_here"
	// CiteReasonUnstatedOrigin means the reach was never stated and no
	// UsedAt place wraps the current session; the source note is returned.
	CiteReasonUnstatedOrigin = "unstated_origin"
)

// MatchResult is the pure matching outcome for one entry against one session.
// When Shown is false Reason carries the fixed-precedence exclusion cause and
// Detail a deterministic English explanation for audits/tests. When Shown is
// true Cite/CiteReason/CitationNote describe the line-tail provenance
// decision; Citations are always returned (a defensive copy) for the assembly
// layer to render localized provenance (ruling R8: the library gives
// structured results; user-facing copy belongs to E4). PlaceUnverified and
// ActorUnverified mark session facts that were too incomplete to verify a
// concrete constraint; the entry is still carried per rulings R4④/R7.
type MatchResult struct {
	Shown           bool       `json:"shown"`
	Reason          HideReason `json:"reason,omitempty"`
	Detail          string     `json:"detail,omitempty"`
	Cite            bool       `json:"cite"`
	CiteReason      string     `json:"cite_reason,omitempty"`
	CitationNote    string     `json:"citation_note,omitempty"`
	Citations       []Citation `json:"citations"`
	PlaceUnverified bool       `json:"place_unverified,omitempty"`
	ActorUnverified bool       `json:"actor_unverified,omitempty"`
}

// Match checks the three computed readings against the current session facts
// under the governing principle: exclusion needs evidence, removing a
// citation needs evidence, and unknown facts neither exclude nor suppress.
//
// Evaluation order: place correction exclusions, positive place constraint
// (with R4④ coarse-session and R4⑤ empty-system handling), actor corrections
// and constraint (R7 unknown actor), time expiry, then the per-session
// citation-tail decision. The first hard failure is reported.
func Match(a Applicability, f SessionFacts) MatchResult {
	r := MatchResult{Shown: true, Citations: cloneCitations(a.Citations)}
	actor := normalizeActorRole(f.Actor)

	ps := f.Place
	sc := placeCoords(ps)
	sessSysUnknown := sc[0] == ""
	// A non-main session that only knows its system (no space/project/task).
	coarseNonMain := !f.MainConversation && finestLevel(sc) <= 0

	placeUnverified := a.Place.SystemUnknown || sessSysUnknown
	actorUnverified := false

	// --- Place correction exclusions (hard evidence) ---
	if a.Place.ExcludeAll {
		lifted := false
		for _, w := range a.Place.WidenedTo {
			if placeCovers(w, ps) {
				lifted = true
				break
			}
		}
		if !lifted {
			return hiddenResult(r, HidePlaceCorrected,
				"corrected as not applicable at every place")
		}
	}
	for _, x := range a.Place.NotApplicableAt {
		if placeCovers(x, ps) {
			return hiddenResult(r, HidePlaceCorrected,
				"corrected as not applicable at "+placeLabel(x))
		}
	}

	// --- Positive place constraint ---
	if a.Place.Value == TriLimited && len(a.Place.LimitedTo) > 0 {
		matched := false
		unknownConstraint := false
		for _, c := range a.Place.LimitedTo {
			cc := placeCoords(c)
			if cc[0] == "" {
				// R4⑤: a constraint with no system is unknown; it never
				// excludes and is surfaced via the unverified mark.
				unknownConstraint = true
				continue
			}
			switch {
			case f.MainConversation:
				// R4③: the main conversation is checked against the system
				// only; its space slug never conflicts with business spaces.
				if cc[0] == sc[0] {
					matched = true
				}
			case coarseNonMain:
				// R4④: a system-only non-main session is not a top ancestor of
				// concrete places; a system-level node still matches, while
				// concrete constraints are unverified (show + mark below).
				if cc[1] == "" && cc[2] == "" && cc[3] == "" && cc[0] == sc[0] {
					matched = true
				}
			default:
				if placeLineMatch(c, ps) {
					matched = true
				}
			}
			if matched {
				break
			}
		}
		if !matched {
			switch {
			case unknownConstraint:
				placeUnverified = true
			case sessSysUnknown:
				// R4⑤: the session system itself is unknown.
				placeUnverified = true
			case coarseNonMain && placeHasConcreteCoordinate(a.Place.LimitedTo):
				// R4④: system matches but the session location is too coarse to
				// verify a concrete place; no evidence of mismatch -> carry.
				placeUnverified = true
			default:
				return hiddenResult(r, HidePlaceMismatch,
					"current place "+placeLabel(ps)+" is not on the entry's limited place line")
			}
		}
	}

	// --- Actor dimension ---
	if a.Actor.ExcludeAll {
		lifted := actor != "" && roleIn(actor, a.Actor.WidenedTo)
		if !lifted {
			return hiddenResult(r, HideActorCorrected,
				"corrected as not applicable for every actor")
		}
	}
	if actor != "" && roleIn(actor, a.Actor.Excluded) {
		return hiddenResult(r, HideActorCorrected,
			"corrected as not applicable for actor "+string(actor))
	}
	if a.Actor.Value == TriLimited && len(a.Actor.LimitedTo) > 0 {
		switch {
		case actor == "":
			// R7: session actor unknown -> carry and mark, never hide.
			actorUnverified = true
		case !roleIn(actor, a.Actor.LimitedTo):
			return hiddenResult(r, HideActorMismatch,
				"current actor "+actorLabel(actor)+" is outside the limited actors ["+rolesLabel(a.Actor.LimitedTo)+"]")
		}
	}

	// --- Time dimension (reuses the locked half-open primitive) ---
	if active, why := timeDimensionActive(a.Time, f.Now); !active {
		return hiddenResult(r, HideExpired, why)
	}

	// --- Citation tail for the unstated place reach, per session ---
	if a.Place.Value == TriUnstated && len(a.Citations) > 0 {
		if citationEvidencedHere(a.Place.UsedAt, f) {
			r.Cite = false
			r.CiteReason = CiteReasonEvidencedHere
			r.CitationNote = ""
		} else {
			r.Cite = true
			r.CiteReason = CiteReasonUnstatedOrigin
			r.CitationNote = RenderCitationNote(a.Citations)
		}
	}

	r.PlaceUnverified = placeUnverified
	r.ActorUnverified = actorUnverified
	return r
}

func hiddenResult(r MatchResult, reason HideReason, detail string) MatchResult {
	r.Shown = false
	r.Reason = reason
	r.Detail = detail
	r.Cite = false
	r.CiteReason = ""
	r.CitationNote = ""
	r.PlaceUnverified = false
	r.ActorUnverified = false
	return r
}

func cloneCitations(cs []Citation) []Citation {
	if len(cs) == 0 {
		return []Citation{}
	}
	out := make([]Citation, len(cs))
	copy(out, cs)
	return out
}

// placeCoords returns normalized coordinates in level order
// [system, space, project, task].
func placeCoords(p Place) [4]string {
	return [4]string{normCoord(p.System), normCoord(p.Space), normCoord(p.Project), normCoord(p.Task)}
}

// finestLevel returns the index of the finest non-empty coordinate
// (0 system .. 3 task), or -1 for an empty place.
func finestLevel(c [4]string) int {
	for i := 3; i >= 0; i-- {
		if c[i] != "" {
			return i
		}
	}
	return -1
}

// systemsMatch enforces the hard system boundary: both sides must name the
// same non-empty system. An empty system is unknown and never matches.
func systemsMatch(a, b Place) bool {
	ca, cb := placeCoords(a), placeCoords(b)
	return ca[0] != "" && cb[0] != "" && ca[0] == cb[0]
}

// lineNoConflict reports no coordinate at the same level conflicts when both
// sides name a non-empty value. A missing middle level (e.g. one side omits
// Space while sharing Project) is tolerated (ruling M4②).
func lineNoConflict(a, b Place) bool {
	ca, cb := placeCoords(a), placeCoords(b)
	for i := 1; i < 4; i++ {
		if ca[i] != "" && cb[i] != "" && ca[i] != cb[i] {
			return false
		}
	}
	return true
}

// placeCovers reports whether target u is at the session position or an
// ancestor of it on the place line: same non-empty system, no conflicting
// named coordinate, and u's finest named level is not narrower than s's.
// This is the directional predicate for exclusions propagating to
// descendants and for the citation-here decision.
func placeCovers(u, s Place) bool {
	if !systemsMatch(u, s) || !lineNoConflict(u, s) {
		return false
	}
	cu, cs := placeCoords(u), placeCoords(s)
	lu, ls := finestLevel(cu), finestLevel(cs)
	if lu < 0 || ls < 0 {
		return false
	}
	return lu <= ls
}

// placeLineMatch is the bidirectional same-line test for positive constraints
// (design 3.2: the current session and the constrained place are on one line
// with one an ancestor of the other).
func placeLineMatch(c, s Place) bool {
	if !systemsMatch(c, s) || !lineNoConflict(c, s) {
		return false
	}
	return placeCovers(c, s) || placeCovers(s, c)
}

// citationEvidencedHere implements the per-session citation suppression rule
// (review ruling R4/R8 follow-up): a UsedAt place on the same line at the
// session position or an ancestor means the locality is already evidenced.
// The main conversation is the top occasion: only a root-level UsedAt node
// (system coordinate only) evidences it; a project-level evidence node below
// main never suppresses the note in the main dialogue. Empty-system nodes
// never suppress (R4⑤).
func citationEvidencedHere(used []Place, f SessionFacts) bool {
	sc := placeCoords(f.Place)
	for _, u := range used {
		uc := placeCoords(u)
		if uc[0] == "" || sc[0] == "" || uc[0] != sc[0] {
			continue
		}
		if f.MainConversation {
			if uc[1] == "" && uc[2] == "" && uc[3] == "" {
				return true
			}
			continue
		}
		if placeCovers(u, f.Place) {
			return true
		}
	}
	return false
}

// timeDimensionActive evaluates the time reading at now. The date interval and
// the resolved to-do close reference both go through the single locked
// settle.Valid half-open primitive (S2); an unresolved to-do reference is an
// open end and never expires.
func timeDimensionActive(t TimeApplicability, now string) (bool, string) {
	tp := TimePoint(strings.TrimSpace(now))
	if t.Vt != nil && !Valid(t.Vt, tp) {
		return false, "the entry's valid-time interval does not cover " + string(tp)
	}
	if t.TodoEnd != nil && strings.TrimSpace(t.TodoEnd.ResolvedAt) != "" {
		end := &entry.ValidTime{T: strings.TrimSpace(t.TodoEnd.ResolvedAt)}
		if !Valid(end, tp) {
			return false, "the referenced to-do " + t.TodoEnd.TodoID + " closed on " + t.TodoEnd.ResolvedAt
		}
	}
	return true, ""
}

// RenderCitationNote renders the deterministic English line-tail provenance
// note from citations. It deduplicates identical coordinate paths and sorts
// the rendered parts; the structured Citations and Place.UsedAt remain the
// source of truth for localized rendering by the E4 assembly layer (R8).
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
