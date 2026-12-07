package settle

import (
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/nwverse/persona-extensions/extensions/enkeep-memory/internal/entry"
)

// E1 applicability library (standing applicability design, sections 3.1-3.3 and
// the E1 work-package row). It turns one learned entry's persisted evidence
// into the three applicability readings - where (place), who is doing
// (actor), when (time) - and Match checks those readings against one current
// session's facts.
//
// Hard constraints of this package:
//
//   - zero I/O: ComputeApplicability and Match never touch the filesystem, the
//     network or any clock; the current moment is the SessionFacts.Now
//     parameter (the same convention as TimePoint/AsOf);
//   - zero model calls and zero self-reported trust: every reading is derived
//     from persisted structured fields and evidence provenance;
//   - deterministic output: every set is deduplicated and sorted by a
//     canonical key and struct field order is fixed, so recomputing the same
//     input yields byte-identical JSON;
//   - the package only reads internal/entry types. It does not mutate entries,
//     does not read or write state files and wires no exit. The orchestration
//     layer adapts entry.Entry into ApplicabilityInput (see
//     ApplicabilityFromEntry) and later packages own persistence and delivery.

// TriState is the three-valued reading of one applicability dimension. The
// third value is a first-class outcome: "nothing in the evidence says" must
// never be defaulted to "everywhere" (design 3.3, 3.5 row 1).
type TriState string

const (
	// TriLimited means positive evidence names the places/actors/times the
	// entry is bound to.
	TriLimited TriState = "limited"
	// TriUnlimited means direct evidence says the bound does not hold (an
	// explicit global scope, the sentence's own unrestricted reading, or the
	// user's direct "it is the same everywhere" correction).
	TriUnlimited TriState = "unlimited"
	// TriUnstated means the entry's own evidence never stated the bound.
	// Matching does not exclude on an unstated dimension; the line tail
	// carries the provenance note instead.
	TriUnstated TriState = "unstated"
)

// System keys for the top level of the place line. The current Persona
// extension's evidence source codes are entry.Src* (S1..S13); rows imported
// from another archive keep that archive's prefix as their system key, because
// two systems have no common ancestor on the place line (design 3.2).
const (
	SystemPersona     = "persona"
	SystemSeed        = "seed"
	SystemSeedPrefix  = "seed:"
	SystemRefPrefix  = "ref:"
	SystemUnknown    = "unknown-system"
)

// sourceCodeRe matches the current entry source codes S1..S13.
var sourceCodeRe = regexp.MustCompile(`^S(?:[1-9]|1[0-3])$`)

// currentRefPrefixes are unit-ref first segments that belong to the current
// Persona sources when a row carries no explicit Source code.
var currentRefPrefixes = map[string]bool{
	"chats": true, "agents": true, "segments": true, "asks": true, "todos": true,
	"about": true, "recordings": true, "memory": true, "docs": true, "kb": true,
	"c": true, "proposal": true, "events": true, "people": true, "projects": true,
	"topics": true,
}

// Place is one coordinate path on the wide-to-narrow place line
//
//	system > space > project-or-workspace > one task/session
//
// An empty coordinate means that level is not specified. A node at a narrower
// level carries the coordinates of its ancestors when the evidence has them.
type Place struct {
	System  string `json:"system,omitempty"`
	Space   string `json:"space,omitempty"`
	Project string `json:"project,omitempty"`
	Task    string `json:"task,omitempty"`
}

// TodoEndRef is the reserved "until a to-do closes" time end (design 3.2/3.3;
// E5 supplies the close event). E1 only holds the reference slot: the package
// never subscribes to events or reads to-dos. ResolvedAt is the close date
// (YYYY-MM-DD) supplied later by the event/daily-read path; empty means the
// reference is unresolved and the end is unknown, so it must not expire the
// entry.
type TodoEndRef struct {
	TodoID     string `json:"todo_id"`
	ResolvedAt string `json:"resolved_at,omitempty"`
}

// Citation is one provenance coordinate returned for the line-end source note
// and for audit. It is built from an evidence row's own source/ref/day.
type Citation struct {
	System string `json:"system,omitempty"`
	Place  Place  `json:"place"`
	Day    string `json:"day,omitempty"`
	Source string `json:"source,omitempty"`
	Ref    string `json:"ref,omitempty"`
	N      int    `json:"n,omitempty"`
}

// ApplicabilityCorrectionType is the pure-library projection of the
// applicability correction kinds the redesign adds to the append-only
// correction log ("not applicable here" / "applies here too") plus
// revocation. The persisted JSONL codec and event types are owned by the E6
// package in corrections.go; E1 computes over this input type only.
type ApplicabilityCorrectionType string

const (
	// ApplicabilityNotHere is the user's "this is not said/applicable here"
	// correction: the target place (or actor) joins the active exclusion set.
	ApplicabilityNotHere ApplicabilityCorrectionType = "not_applicable_here"
	// ApplicabilityHereToo is the user's "this applies here too" correction:
	// the target joins the said/used growth set. When All and DirectUser are
	// both set it is the direct "it is the same everywhere" statement that
	// raises the place/actor value to unlimited (evidence grading from the
	// 2026-12-05 master plan).
	ApplicabilityHereToo ApplicabilityCorrectionType = "applies_here_too"
	// ApplicabilityRevoke revokes an earlier correction identified by Revokes
	// (its event ID). Replay is append order, matching the correction log.
	ApplicabilityRevoke ApplicabilityCorrectionType = "revoke_applicability"
)

// ApplicabilityCorrection is one correction event for one entry. Exactly one
// dimension target is set: Place for the where dimension, Actor for the who
// dimension; All targets the whole dimension.
type ApplicabilityCorrection struct {
	ID         string                      `json:"id"`
	At         string                      `json:"at,omitempty"`
	Type       ApplicabilityCorrectionType `json:"type"`
	Revokes    string                      `json:"revokes,omitempty"`
	Place      *Place                      `json:"place,omitempty"`
	Actor      ActorRole                   `json:"actor,omitempty"`
	All        bool                        `json:"all,omitempty"`
	DirectUser bool                        `json:"direct_user,omitempty"`
}

// ApplicabilityInput is the one-entry projection fed to ComputeApplicability.
// Every field is data already persisted on entry.Entry or on its correction
// log; the orchestration layer adapts persisted entries into this shape (see
// ApplicabilityFromEntry). The computation never reaches outside the struct.
type ApplicabilityInput struct {
	// ID is the entry id, carried to the output for audit only; it does not
	// affect any reading.
	ID string `json:"id,omitempty"`

	// Scopes mirrors entry.Entry.Scopes (Kind is one of entry.Scope*).
	Scopes []entry.Scope `json:"scopes,omitempty"`
	// LegacyDefaultGlobal reports that a Scope{Kind:entry.ScopeGlobal} was
	// written by the old "no scope written -> global" default fill
	// (curate.scopesOf before the applicability redesign). Such a global is
	// not an explicit "everywhere" claim: per design 3.5 row 1 it reads as
	// unstated, while the evidence origins still record where the entry was
	// said. The persisted entry does not record this distinction; the adapter
	// supplies it (E1 open point U1, reported to the supervisor).
	LegacyDefaultGlobal bool `json:"legacy_default_global,omitempty"`

	// PersonFact marks a fact about the user themselves (entry.SelfFact or a
	// core-profile entry). Facts follow the person: their place is inherently
	// unlimited and an imported workspace marker stays citation only
	// (design 3.3).
	PersonFact bool `json:"person_fact,omitempty"`

	// Reach and Horizon mirror entry.Leverage.Reach/Horizon, the daily pass's
	// reading of how far/how long the sentence claimed to reach. They are
	// demoted to one evidence class for the three dimensions (design 3.5
	// rows 2 and 4): Reach feeds the place reading; Horizon is kept as rough
	// basis wording and never produces a computed deadline.
	Reach   string `json:"reach,omitempty"`
	Horizon string `json:"horizon,omitempty"`

	// Vt is the entry envelope valid-time block. The time dimension reuses the
	// locked settle.Valid half-open primitive unchanged.
	Vt *entry.ValidTime `json:"vt,omitempty"`

	// Seed mirrors entry.Entry.Seed: the import archive's scope and expiry
	// markers (design 3.5 row 7). Seed.Effective seeds the valid-from bound;
	// Seed.Expiring ("recent"/"role") is a rough marker kept as basis only.
	Seed *entry.SeedInfo `json:"seed,omitempty"`

	// TodoEnd is the reserved to-do-close end reference.
	TodoEnd *TodoEndRef `json:"todo_end,omitempty"`

	// AddressedActors is the sentence's explicit "who this is for" reading
	// after the reference is resolved (design 3.2: the actor value comes
	// from what the sentence names plus the evidence session classes). The
	// adapter projects it from the entry's structured audience/runtime
	// signals and the E2 extraction; empty means the sentence names no actor.
	AddressedActors []ActorRole `json:"addressed_actors,omitempty"`

	// Evidence mirrors entry.Entry.Evidence. Source/Ref classify the system
	// prefix; SessionClass feeds the actor seen-set; Workspace/Space stamp
	// the place coordinates.
	Evidence []entry.Evidence `json:"evidence"`

	// Corrections are the applicability correction events for this entry,
	// replayed in append order.
	Corrections []ApplicabilityCorrection `json:"corrections,omitempty"`
}

// PlaceApplicability is the computed where reading (design 3.1).
type PlaceApplicability struct {
	// Value is the three-way place reading.
	Value TriState `json:"value"`
	// LimitedTo are the positive named binding nodes (structured project
	// scopes, the sentence's one-off/project reach reading). Matching applies
	// the line rule to these only when Value is TriLimited.
	LimitedTo []Place `json:"limited_to"`
	// UsedAt is the set of places where the entry was said or used: every
	// evidence origin plus "applies here too" correction targets. It is the
	// growth record and the citation source; it never narrows by itself.
	UsedAt []Place `json:"used_at"`
	// NotApplicableAt is the active set of places corrected as not
	// applicable (revoked events removed). These are hard exclusions at the
	// node and its descendants regardless of Value.
	NotApplicableAt []Place `json:"not_applicable_at"`
	// ExcludeAll is set by an active "not applicable everywhere" correction.
	ExcludeAll bool `json:"exclude_all,omitempty"`
	// Basis lists deterministic evidence codes behind the reading (audit).
	Basis []string `json:"basis"`
}

// ActorApplicability is the computed who-is-doing reading (design 3.2).
type ActorApplicability struct {
	Value      TriState   `json:"value"`
	LimitedTo  []ActorRole `json:"limited_to"`
	SeenAt     []ActorRole `json:"seen_at"`
	Excluded   []ActorRole `json:"excluded"`
	ExcludeAll bool        `json:"exclude_all,omitempty"`
	Basis      []string    `json:"basis"`
}

// TimeApplicability is the computed when reading (design 3.2/3.3, 3.5 row 5).
type TimeApplicability struct {
	// Vt is the effective interval used by matching: the entry envelope block
	// with the seed effective marker filling an empty valid-from.
	Vt *entry.ValidTime `json:"vt,omitempty"`
	// TodoEnd carries the reserved to-do-close reference (with any later
	// resolved close date).
	TodoEnd *TodoEndRef `json:"todo_end,omitempty"`
	// RoughHorizon is the coarse duration reading (days/weeks/months/lasting)
	// kept as basis wording only; "a few weeks/months" never gets a
	// system-computed deadline (design 3.3).
	RoughHorizon string `json:"rough_horizon,omitempty"`
	// SeedExpiring is the seed expiry marker ("recent"/"role") kept as basis.
	SeedExpiring string `json:"seed_expiring,omitempty"`
	Basis        []string `json:"basis"`
}

// Applicability is the deterministic result of ComputeApplicability: the
// three readings plus the deduplicated citation coordinates. All slices are
// non-nil and sorted so repeated computation and JSON encoding are stable.
type Applicability struct {
	ID        string             `json:"id,omitempty"`
	Place     PlaceApplicability `json:"place"`
	Actor     ActorApplicability  `json:"actor"`
	Time      TimeApplicability  `json:"time"`
	Citations []Citation         `json:"citations"`
}

// SystemOfSource classifies the top-level system an evidence row belongs to
// from its persisted source code and unit-ref prefix (design 3.1: the system
// dimension is only recoverable from the source prefix today). It is a pure
// function: the same (source, ref) always yields the same key.
func SystemOfSource(source, ref string) string {
	src := strings.TrimSpace(source)
	rf := strings.TrimSpace(ref)
	if sourceCodeRe.MatchString(strings.ToUpper(src)) {
		return SystemPersona
	}
	if src == SystemSeed || strings.HasPrefix(rf, SystemSeed+"/") {
		if strings.HasPrefix(rf, SystemSeed+"/") {
			origin := strings.SplitN(strings.TrimPrefix(rf, SystemSeed+"/"), "/", 2)[0]
			if o := normCoord(origin); o != "" {
				return SystemSeedPrefix + o
			}
		}
		return SystemSeed
	}
	if src != "" {
		return normCoord(src)
	}
	if p := refFirstSegment(rf); p != "" {
		if currentRefPrefixes[p] {
			return SystemPersona
		}
		return SystemRefPrefix + p
	}
	return ""
}

// ActorFromSessionClass maps a persisted evidence session class to the coarse
// actor role used by the actor dimension. The direct-human class is the main
// conversation in this projection; direction-leader topology is not carried
// by SessionClass and is supplied by the caller's SessionFacts.Actor / the
// explicit AddressedActors reading. Unknown/empty classes map to false so
// legacy rows without the stamp never infer an actor.
func ActorFromSessionClass(c entry.SessionClass) (ActorRole, bool) {
	switch c {
	case entry.SessionDirectHuman:
		return ActorMain, true
	case entry.SessionCodingAgent, entry.SessionDispatchedTask, entry.SessionMetaDev:
		return ActorWorker, true
	case entry.SessionScheduled:
		return ActorBackground, true
	default:
		return "", false
	}
}

// ComputeApplicability derives the three applicability readings from one
// entry projection. It is the E1 pure calculation: no I/O, no model, no
// clock. The result is deterministic for a given input and independent of
// the order of evidence rows and correction events that do not change
// append-order semantics (corrections themselves are replayed in slice order,
// which is the persisted log order).
func ComputeApplicability(in ApplicabilityInput) Applicability {
	app := Applicability{
		ID:        strings.TrimSpace(in.ID),
		Citations: buildCitations(in.Evidence),
	}
	corr := replayApplicabilityCorrections(in.Corrections)

	app.Place = computePlace(in, corr)
	app.Actor = computeActor(in, corr)
	app.Time = computeTime(in)
	return app
}

// correctionState is the folded effect of the applicability correction log
// after revocation replay.
type correctionState struct {
	placeNarrow          []Place
	placeWiden           []Place
	placeAllNarrow       bool
	placeAllWidenDirect  bool
	actorExcluded        []ActorRole
	actorAllNarrow      bool
	actorWidenDirectAll  bool
}

// replayApplicabilityCorrections folds events in append order. A Revoke event
// marks its Revokes id as revoked; events carrying a revoked id are skipped.
// The two-pass fold makes revocation order-independent for the final set and
// keeps the append-only log semantics (the log itself is never rewritten).
func replayApplicabilityCorrections(events []ApplicabilityCorrection) correctionState {
	revoked := map[string]bool{}
	for _, c := range events {
		if c.Type == ApplicabilityRevoke {
			if id := strings.TrimSpace(c.Revokes); id != "" {
				revoked[id] = true
			}
		}
	}
	st := correctionState{}
	for _, c := range events {
		if id := strings.TrimSpace(c.ID); id != "" && revoked[id] {
			continue
		}
		switch c.Type {
		case ApplicabilityNotHere:
			if c.All {
				if c.Actor != "" {
					st.actorAllNarrow = true
				} else {
					st.placeAllNarrow = true
				}
			}
			if c.Place != nil {
				st.placeNarrow = append(st.placeNarrow, *c.Place)
			}
			if c.Actor != "" {
				st.actorExcluded = append(st.actorExcluded, c.Actor)
			}
		case ApplicabilityHereToo:
			if c.All && c.DirectUser {
				if c.Actor != "" {
					st.actorWidenDirectAll = true
				} else {
					st.placeAllWidenDirect = true
				}
			}
			if c.Place != nil {
				st.placeWiden = append(st.placeWiden, *c.Place)
			}
			// An actor-targeted "here too" is recorded as an explicit
			// addressee by the caller through AddressedActors; the correction
			// fold only carries the direct universal flip.
		case ApplicabilityRevoke:
			// Effect applied through the revoked-id set above.
		}
	}
	return st
}

func computePlace(in ApplicabilityInput, corr correctionState) PlaceApplicability {
	p := PlaceApplicability{
		Value:           TriUnstated,
		LimitedTo:       []Place{},
		UsedAt:          []Place{},
		NotApplicableAt: dedupPlaces(corr.placeNarrow),
		Basis:           []string{},
	}
	p.ExcludeAll = corr.placeAllNarrow

	used := make([]Place, 0, len(in.Evidence)+len(corr.placeWiden))
	limitedNodes := make([]Place, 0)
	basis := make([]string, 0)
	limited, unlimited := false, false

	// Every evidence origin is a "said/used at" place. Provenance is evidence
	// about where the line was spoken, never a default scope (design 3.3:
	// the sentence not stating a bound stays unstated; the source does not
	// substitute for the condition). The growth set carries the stamped
	// location anchor (system/space/project); the exact unit ref stays in
	// Citation.Ref and in task-level LimitedTo anchors, so the per-session
	// citation-here rule compares places at the named granularity.
	for _, ev := range in.Evidence {
		used = append(used, evidenceUsedPlace(ev))
	}
	used = append(used, corr.placeWiden...)

	// A bare project scope carries no system coordinate of its own; when all
	// evidence origins classify to exactly one system, attach it so the scope
	// node sits on the same line. With zero or multiple systems the system
	// stays unspecified and line matching treats it as compatible.
	systems := map[string]bool{}
	for _, u := range used {
		if u.System != "" {
			systems[u.System] = true
		}
	}
	scopeSystem := ""
	if len(systems) == 1 {
		for s := range systems {
			scopeSystem = s
		}
	}

	for _, sc := range in.Scopes {
		switch strings.TrimSpace(sc.Kind) {
		case entry.ScopeGlobal:
			if in.LegacyDefaultGlobal {
				// Old default fill: indistinguishable from "nothing written"
				// at the persisted layer; do not declare unlimited (U1).
				basis = append(basis, "legacy_default_global_is_unstated")
			} else {
				unlimited = true
				basis = append(basis, "explicit_global_scope")
			}
		case entry.ScopeProject:
			name := strings.TrimSpace(sc.Name)
			if name == "" {
				continue
			}
			node := Place{System: scopeSystem, Project: name}
			if in.PersonFact {
				// A self fact follows the person; the imported workspace is
				// citation only (design 3.3).
				used = append(used, node)
				basis = append(basis, "person_fact_scope_as_citation")
			} else {
				limited = true
				limitedNodes = append(limitedNodes, node)
				basis = append(basis, "project_scope")
			}
		case entry.ScopeRuntime:
			// A runtime names an assistant product; the coarse actor roles
			// are carried by AddressedActors/SessionClass, and machine/tool
			// conditions stay in the full condition sentence.
			basis = append(basis, "runtime_scope_not_place_line")
		case entry.ScopeObject:
			// A machine/tool/service object is not a level of the place line;
			// it is one of the open conditions the current assistant judges
			// from the complete condition sentence.
			basis = append(basis, "object_scope_to_condition_sentence")
		}
	}

	if in.PersonFact {
		unlimited = true
		basis = append(basis, "person_fact_place_unlimited")
	}

	switch strings.TrimSpace(in.Reach) {
	case entry.ReachOneOff:
		// The extraction read "only this one occasion": bind to the specific
		// evidence task/session nodes.
		limited = true
		basis = append(basis, "reach_one_off_task")
		for _, ev := range in.Evidence {
			if node := evidencePlace(ev); node.Task != "" {
				limitedNodes = append(limitedNodes, node)
			}
		}
	case entry.ReachProject:
		// "Within one project": bind to the distinct project coordinates on
		// the evidence rows (the structured project scope above covers the
		// scope field itself).
		limited = true
		basis = append(basis, "reach_project")
		seen := map[string]bool{}
		for _, ev := range in.Evidence {
			node := evidencePlace(ev)
			if node.Project == "" {
				continue
			}
			bare := Place{System: node.System, Space: node.Space, Project: node.Project}
			k := placeKey(bare)
			if !seen[k] {
				seen[k] = true
				limitedNodes = append(limitedNodes, bare)
			}
		}
	case entry.ReachCrossProject:
		// A claim across projects is widening evidence but does not name the
		// space/system levels; it is recorded as basis and does not create a
		// positive binding node. The unstated/unlimited fold below decides
		// the summary value from the stronger signals.
		basis = append(basis, "reach_cross_project_claim")
	case entry.ReachEveryTurn:
		// The sentence itself was read as unrestricted in place.
		unlimited = true
		basis = append(basis, "reach_every_turn_claim")
	}

	if corr.placeAllWidenDirect {
		unlimited = true
		basis = append(basis, "direct_user_everywhere")
	}

	p.LimitedTo = dedupPlaces(limitedNodes)
	p.UsedAt = dedupPlaces(used)
	p.Basis = sortedUniqueStrings(basis)
	switch {
	case unlimited:
		p.Value = TriUnlimited
	case limited:
		p.Value = TriLimited
	default:
		p.Value = TriUnstated
	}
	return p
}

func computeActor(in ApplicabilityInput, corr correctionState) ActorApplicability {
	a := ActorApplicability{
		Value:     TriUnstated,
		LimitedTo: []ActorRole{},
		SeenAt:    []ActorRole{},
		Excluded:  sortedUniqueRoles(corr.actorExcluded),
		Basis:     []string{},
	}
	a.ExcludeAll = corr.actorAllNarrow

	seen := make([]ActorRole, 0, len(in.Evidence))
	for _, ev := range in.Evidence {
		if role, ok := ActorFromSessionClass(ev.SessionClass); ok {
			seen = append(seen, role)
		}
	}
	a.SeenAt = sortedUniqueRoles(seen)

	if len(in.AddressedActors) > 0 {
		a.LimitedTo = sortedUniqueRoles(in.AddressedActors)
		a.Value = TriLimited
		a.Basis = append(a.Basis, "sentence_addressee")
	}
	if corr.actorWidenDirectAll {
		a.Value = TriUnlimited
		a.LimitedTo = []ActorRole{}
		a.Basis = append(a.Basis, "direct_user_all_actors")
	}
	a.Basis = sortedUniqueStrings(a.Basis)
	return a
}

func computeTime(in ApplicabilityInput) TimeApplicability {
	t := TimeApplicability{Basis: []string{}}
	basis := make([]string, 0)

	eff := &entry.ValidTime{}
	if in.Vt != nil {
		*eff = *in.Vt
		if strings.TrimSpace(in.Vt.F) != "" || strings.TrimSpace(in.Vt.T) != "" {
			basis = append(basis, "valid_time_block")
		}
	}
	if in.Seed != nil {
		if d := strings.TrimSpace(in.Seed.Effective); d != "" && strings.TrimSpace(eff.F) == "" {
			eff.F = d
			basis = append(basis, "seed_effective_from")
		}
		if m := strings.TrimSpace(in.Seed.Expiring); m != "" {
			t.SeedExpiring = m
			basis = append(basis, "seed_expiring_marker")
		}
	}
	if h := strings.TrimSpace(in.Horizon); h != "" {
		t.RoughHorizon = h
		basis = append(basis, "horizon_rough:"+h)
	}
	if in.TodoEnd != nil {
		t.TodoEnd = &TodoEndRef{
			TodoID:     strings.TrimSpace(in.TodoEnd.TodoID),
			ResolvedAt: strings.TrimSpace(in.TodoEnd.ResolvedAt),
		}
		basis = append(basis, "todo_end_reference")
	}

	if strings.TrimSpace(eff.F) == "" && strings.TrimSpace(eff.T) == "" {
		t.Vt = nil
	} else {
		if strings.TrimSpace(eff.P) == "" {
			eff.P = inferTimePrecision(eff.F, eff.T)
		}
		t.Vt = eff
	}
	t.Basis = sortedUniqueStrings(basis)
	return t
}

// ApplicabilityFromEntry projects a persisted entry into the pure input.
// legacyDefaultGlobal must be true when the entry's global scope is the old
// default fill rather than an explicit claim; the persisted entry does not
// record that distinction (E1 open point U1). Corrections are the
// applicability correction events adapted from the correction log by the
// later E6 wiring; nil for entries without such events.
func ApplicabilityFromEntry(e *entry.Entry, legacyDefaultGlobal bool, corrections []ApplicabilityCorrection) ApplicabilityInput {
	in := ApplicabilityInput{
		ID:                  e.ID,
		Scopes:              e.Scopes,
		LegacyDefaultGlobal: legacyDefaultGlobal,
		PersonFact:          entry.SelfFact(e) || e.MemoryClass == entry.ClassCoreProfile,
		Evidence:            e.Evidence,
		Seed:                e.Seed,
		Corrections:         corrections,
	}
	if e.Vt != nil {
		in.Vt = e.Vt
	}
	if e.Leverage != nil {
		in.Reach = e.Leverage.Reach
		in.Horizon = e.Leverage.Horizon
	}
	return in
}

// evidencePlace projects one evidence row onto the full place line including
// the unit coordinate as the task/session level. The task/session coordinate
// is the unit ref itself (e.g. "chats/<id>", "agents/<id>"). It is used for
// citation coordinates and task-level binding nodes (ReachOneOff).
func evidencePlace(ev entry.Evidence) Place {
	return Place{
		System:  SystemOfSource(ev.Source, ev.Ref),
		Space:   strings.TrimSpace(ev.Space),
		Project: strings.TrimSpace(ev.Workspace),
		Task:    strings.TrimSpace(ev.Ref),
	}
}

// evidenceUsedPlace projects one evidence row onto the growth/citation place
// set at the granularity of the location stamped on the row: the system
// classified from the source prefix, the space slug and the project/workspace
// name. The unit ref is the exact utterance coordinate and is kept on
// Citation rather than as a task-level member of the UsedAt set.
func evidenceUsedPlace(ev entry.Evidence) Place {
	return Place{
		System:  SystemOfSource(ev.Source, ev.Ref),
		Space:   strings.TrimSpace(ev.Space),
		Project: strings.TrimSpace(ev.Workspace),
	}
}

// buildCitations returns the deduplicated, deterministically ordered
// citation coordinates of the evidence rows.
func buildCitations(evs []entry.Evidence) []Citation {
	out := make([]Citation, 0, len(evs))
	seen := map[string]bool{}
	for _, ev := range evs {
		c := Citation{
			System: strings.TrimSpace(SystemOfSource(ev.Source, ev.Ref)),
			Place:  evidencePlace(ev),
			Day:    strings.TrimSpace(ev.Day),
			Source: strings.TrimSpace(ev.Source),
			Ref:    strings.TrimSpace(ev.Ref),
			N:      ev.N,
		}
		key := strings.Join([]string{c.Source, c.Ref, c.Day, strconv.Itoa(c.N)}, "\x1f")
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Day != out[j].Day {
			return out[i].Day < out[j].Day
		}
		if out[i].Source != out[j].Source {
			return out[i].Source < out[j].Source
		}
		if out[i].Ref != out[j].Ref {
			return out[i].Ref < out[j].Ref
		}
		return out[i].N < out[j].N
	})
	return out
}

// normCoord is the fingerprint-grade normalization for place coordinates:
// trimmed, case-folded and whitespace-collapsed. Display values are preserved
// on the structs; keys use the normalized form.
func normCoord(s string) string {
	return strings.Join(strings.Fields(strings.ToLower(strings.TrimSpace(s))), " ")
}

func placeKey(p Place) string {
	return strings.Join([]string{
		normCoord(p.System), normCoord(p.Space), normCoord(p.Project), normCoord(p.Task),
	}, "\x1f")
}

func placeEmpty(p Place) bool {
	return normCoord(p.System) == "" && normCoord(p.Space) == "" &&
		normCoord(p.Project) == "" && normCoord(p.Task) == ""
}

// dedupPlaces deduplicates places by canonical key and returns them sorted by
// key, so output order never depends on input slice order.
func dedupPlaces(ps []Place) []Place {
	seen := map[string]bool{}
	out := make([]Place, 0, len(ps))
	for _, p := range ps {
		if placeEmpty(p) {
			continue
		}
		k := placeKey(p)
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return placeKey(out[i]) < placeKey(out[j]) })
	return out
}

func sortedUniqueRoles(rs []ActorRole) []ActorRole {
	seen := map[ActorRole]bool{}
	out := make([]ActorRole, 0, len(rs))
	for _, r := range rs {
		r = ActorRole(normCoord(string(r)))
		if r == "" || seen[r] {
			continue
		}
		seen[r] = true
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return string(out[i]) < string(out[j]) })
	return out
}

func sortedUniqueStrings(ss []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(ss))
	for _, s := range ss {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

func refFirstSegment(ref string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return ""
	}
	if i := strings.IndexByte(ref, '/'); i >= 0 {
		return ref[:i]
	}
	return ref
}

// inferTimePrecision maps the finest precision carried by the bounds to the
// entry.ValidTime.P vocabulary.
func inferTimePrecision(f, t string) string {
	r := precYear
	for _, b := range []string{f, t} {
		if pr := datePrecision(b); pr > r {
			r = pr
		}
	}
	switch r {
	case precDay:
		return entry.VTPrecDay
	case precMonth:
		return entry.VTPrecMonth
	default:
		return entry.VTPrecYear
	}
}
