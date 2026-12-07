package settle

import (
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/nwverse/persona-extensions/extensions/enkeep-memory/internal/entry"
)

// E1 applicability library (standing applicability design, sections 3.1-3.3 and
// the E1 work-package row, plus the E1 review rulings R1-R8). It turns one
// learned entry's persisted evidence into the three applicability readings -
// where (place), who is doing (actor), when (time) - and Match checks those
// readings against one current session's facts.
//
// Governing principle (review ruling): exclusion needs evidence, and removing
// a provenance tail also needs evidence; when something is unknown the library
// neither excludes nor suppresses the citation, and marks the uncertainty in
// the result.
//
// Hard constraints:
//
//   - zero I/O: ComputeApplicability and Match never touch the filesystem, the
//     network or any clock; the current moment is the SessionFacts.Now
//     parameter (the same convention as TimePoint/AsOf);
//   - zero model calls and zero self-reported trust: every reading is derived
//     from persisted structured fields and evidence provenance;
//   - deterministic output: every set is deduplicated and sorted by a
//     canonical key with order-independent display values, and struct field
//     order is fixed, so recomputing the same input yields byte-identical
//     JSON regardless of evidence row order;
//   - the package only reads internal/entry types. It does not mutate entries,
//     does not read or write state files and wires no exit. The orchestration
//     layer adapts entry.Entry into ApplicabilityInput (see
//     ApplicabilityFromEntry) and later packages own persistence/delivery.

// TriState is the three-valued reading of one applicability dimension. The
// third value is a first-class outcome: "nothing in the evidence says" must
// never be defaulted to "everywhere" (design 3.3, 3.5 row 1; ruling R2).
type TriState string

const (
	// TriLimited means positive evidence names the places/actors/times the
	// entry is bound to, and at least one concrete binding node/role/bound
	// exists.
	TriLimited TriState = "limited"
	// TriUnlimited means direct evidence says the bound does not hold: the
	// user's own direct everywhere statement, a fact about the user
	// (person fact), or an explicit non-legacy-default global scope. Model
	// frequency/horizon readings never raise a dimension to unlimited.
	TriUnlimited TriState = "unlimited"
	// TriUnstated means the entry's evidence never stated the bound.
	// Matching does not exclude on an unstated dimension; the line tail
	// carries provenance unless a used place wraps the current session.
	TriUnstated TriState = "unstated"
)

// System keys for the top level of the place line. The current Persona
// extension's evidence source codes are entry.Src* (S1..S13); rows imported
// from another archive keep that archive's normalized source key, because two
// systems have no common ancestor on the place line (design 3.2).
const (
	SystemPersona  = "persona"
	SystemSeed     = "seed"
	SystemRefPref  = "ref:"
	SystemUnknown  = "unknown-system"
	defaultMainSpace = "main"
)

// sourceCodeRe matches the current entry source codes S1..S13.
var sourceCodeRe = regexp.MustCompile(`^S(?:[1-9]|1[0-3])$`)

// currentRefPrefixes are unit-ref first segments that belong to the current
// Persona sources when a row carries no explicit Source code. Lookup is
// case-insensitive (keys are lower-cased).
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
// An empty coordinate means that level is not specified. Coordinates are
// compared case-insensitively after normalization; display values are kept as
// supplied but deduplication picks an order-independent representative.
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
// and for audit. It is built from an evidence row or a seed origin.
type Citation struct {
	System string `json:"system,omitempty"`
	Place  Place  `json:"place"`
	Day    string `json:"day,omitempty"`
	Source string `json:"source,omitempty"`
	Ref    string `json:"ref,omitempty"`
	N      int    `json:"n,omitempty"`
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
	// not an explicit "everywhere" claim: per design 3.5 row 1 and ruling R1
	// it reads as unstated, while the evidence/seed origins still record
	// where the entry was said. The persisted entry does not record this
	// distinction; the adapter supplies it (E1 open point U1, owned by E6).
	LegacyDefaultGlobal bool `json:"legacy_default_global,omitempty"`

	// PersonFact marks a fact about the user themselves (entry.SelfFact or a
	// core-profile entry). Facts follow the person: their place is inherently
	// unlimited and an imported workspace marker stays citation only
	// (design 3.3, ruling R1).
	PersonFact bool `json:"person_fact,omitempty"`

	// MainSpaceNames lists the space slugs that denote the main conversation
	// space in the caller's deployment (ruling R4③: not hard-coded). The
	// unstamped empty space always counts as the main/default origin; when
	// the list is empty the library uses ["main"].
	MainSpaceNames []string `json:"main_space_names,omitempty"`

	// Reach and Horizon mirror entry.Leverage.Reach/Horizon, the daily pass's
	// reading of how far/how long the sentence claimed to reach. They are
	// evidence only: ReachOneOff/ReachProject bind a place only when they
	// resolve to concrete coordinates; ReachCrossProject/ReachEveryTurn are
	// frequency/breadth readings recorded in Basis and never raise the place
	// value to unlimited (ruling R1). Horizon is rough duration wording and
	// never produces a computed deadline.
	Reach   string `json:"reach,omitempty"`
	Horizon string `json:"horizon,omitempty"`

	// TimeUnlimitedStated is true only when the user directly stated the rule
	// holds long-term ("from now on", "always") for the time dimension
	// (ruling R6). The model-read Horizon=="lasting" does not set it. It
	// defaults to false; the E2/E6 wiring supplies the direct-statement
	// signal.
	TimeUnlimitedStated bool `json:"time_unlimited_stated,omitempty"`

	// Vt is the entry envelope valid-time block. The time dimension reuses the
	// locked settle.Valid half-open primitive unchanged.
	Vt *entry.ValidTime `json:"vt,omitempty"`

	// Seed mirrors entry.Entry.Seed: the import archive's origin and expiry
	// markers (design 3.5 row 7, ruling R5). Seed.Source is itself a system
	// origin and citation even when the entry has no evidence rows (hypothesis
	// seed imports). Seed.Effective seeds the valid-from bound; Seed.Expiring
	// ("recent"/"role") is a rough marker kept as basis only.
	Seed *entry.SeedInfo `json:"seed,omitempty"`

	// TodoEnd is the reserved to-do-close end reference.
	TodoEnd *TodoEndRef `json:"todo_end,omitempty"`

	// AddressedActors is the sentence's explicit "who this is for" reading
	// after the reference is resolved (design 3.2; ruling R2). Blank entries
	// are normalized away; an empty resulting list means the actor dimension
	// is unstated. The adapter projects it from the entry's structured
	// audience/runtime signals and the E2 extraction.
	AddressedActors []ActorRole `json:"addressed_actors,omitempty"`

	// Evidence mirrors entry.Entry.Evidence. Source/Ref classify the system
	// prefix; SessionClass feeds the actor seen-set and main-origin
	// projection; Workspace/Space stamp the place coordinates.
	Evidence []entry.Evidence `json:"evidence"`

	// Corrections are the applicability correction events for this entry,
	// replayed in append order by applicability_corrections.go.
	Corrections []ApplicabilityCorrection `json:"corrections,omitempty"`
}

// PlaceApplicability is the computed where reading (design 3.1).
type PlaceApplicability struct {
	// Value is the three-way place reading.
	Value TriState `json:"value"`
	// LimitedTo are the positive binding nodes: resolved project/one-off
	// scope and reach nodes, plus active concrete correction widens when the
	// base reading is limited. Empty when Value is unlimited or unstated.
	LimitedTo []Place `json:"limited_to"`
	// UsedAt is the set of places where the entry was said or used: evidence
	// location anchors, the seed origin and active "applies here too"
	// targets. It is the growth record and the citation source; it never
	// narrows by itself.
	UsedAt []Place `json:"used_at"`
	// NotApplicableAt is the active set of places corrected as not
	// applicable (revoked/overridden events removed). These are hard
	// exclusions at the node and its descendants regardless of Value.
	NotApplicableAt []Place `json:"not_applicable_at"`
	// WidenedTo is the active set of concrete "applies here too" correction
	// targets, kept separate for the global-exclusion lift check and audit.
	WidenedTo []Place `json:"widened_to,omitempty"`
	// ExcludeAll is set by an active global "not applicable everywhere"
	// correction (unless a later direct global widening overrode it).
	ExcludeAll bool `json:"exclude_all,omitempty"`
	// SystemUnknown marks that a constraint/evidence/correction place carries
	// no usable system key (ruling R4⑤): such nodes neither exclude nor
	// suppress citations and the uncertainty is surfaced.
	SystemUnknown bool `json:"system_unknown,omitempty"`
	// Basis lists deterministic evidence codes behind the reading (audit).
	Basis []string `json:"basis"`
}

// ActorApplicability is the computed who-is-doing reading (design 3.2).
type ActorApplicability struct {
	Value      TriState   `json:"value"`
	LimitedTo  []ActorRole `json:"limited_to"`
	SeenAt     []ActorRole `json:"seen_at"`
	Excluded   []ActorRole `json:"excluded"`
	WidenedTo  []ActorRole `json:"widened_to,omitempty"`
	ExcludeAll bool        `json:"exclude_all,omitempty"`
	Basis      []string    `json:"basis"`
}

// TimeApplicability is the computed when reading (design 3.2/3.3, 3.5 row 5,
// ruling R6).
type TimeApplicability struct {
	// Value is the three-way time reading: limited when an interval bound or
	// a to-do reference exists; unlimited only when TimeUnlimitedStated is
	// set by a direct long-term statement; unstated otherwise. Unlimited and
	// unstated behave identically in matching (never expire).
	Value TriState `json:"value"`
	// Vt is the effective interval used by matching: the entry envelope block
	// with the seed effective marker filling an empty valid-from. Precision
	// is left as supplied for settle.Valid to interpret.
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

// SystemOfSource classifies the top-level system an evidence/seed origin
// belongs to from its persisted source code and unit-ref prefix (design 3.1:
// the system dimension is only recoverable from the source prefix today;
// ruling R5: seed/<origin> refs and a seed Source of the same origin map to
// one key, and all keys are lower-cased). It is a pure function: the same
// (source, ref) always yields the same key.
func SystemOfSource(source, ref string) string {
	src := strings.TrimSpace(source)
	rf := strings.TrimSpace(ref)
	if sourceCodeRe.MatchString(strings.ToUpper(src)) {
		return SystemPersona
	}
	lowerRef := strings.ToLower(rf)
	if strings.EqualFold(src, SystemSeed) || strings.HasPrefix(lowerRef, SystemSeed+"/") {
		if origin := seedOriginFromRef(rf); origin != "" {
			return normCoord(origin)
		}
		if src != "" && !strings.EqualFold(src, SystemSeed) {
			return normCoord(src)
		}
		return SystemSeed
	}
	if src != "" {
		return normCoord(src)
	}
	if p := refFirstSegment(rf); p != "" {
		np := normCoord(p)
		if currentRefPrefixes[np] {
			return SystemPersona
		}
		return SystemRefPref + np
	}
	return ""
}

// seedOriginFromRef extracts the origin segment of a "seed/<origin>/<id>"
// ref. The prefix match is case-insensitive; the returned segment is
// normalized by the caller.
func seedOriginFromRef(ref string) string {
	trimmed := strings.TrimSpace(ref)
	if len(trimmed) < len(SystemSeed)+1 {
		return ""
	}
	if !strings.EqualFold(trimmed[:len(SystemSeed)+1], SystemSeed+"/") {
		return ""
	}
	rest := trimmed[len(SystemSeed)+1:]
	return strings.TrimSpace(strings.SplitN(rest, "/", 2)[0])
}

// seedOriginSystem returns the normalized system key of a seed import source.
func seedOriginSystem(seed *entry.SeedInfo) string {
	if seed == nil {
		return ""
	}
	return normCoord(strings.TrimSpace(seed.Source))
}

// seedCitation builds the provenance coordinate for a seed origin. The day
// uses the user-confirmed date when present, otherwise the import timestamp
// truncated to a day.
func seedCitation(seed *entry.SeedInfo) Citation {
	sys := seedOriginSystem(seed)
	day := strings.TrimSpace(seed.Confirmed)
	if day == "" {
		day = strings.TrimSpace(seed.Imported)
	}
	if len(day) >= 10 && day[4] == '-' && day[7] == '-' {
		day = day[:10]
	}
	ref := ""
	src := strings.TrimSpace(seed.Source)
	id := strings.TrimSpace(seed.ID)
	if src != "" && id != "" {
		ref = SystemSeed + "/" + src + "/" + id
	}
	return Citation{System: sys, Place: Place{System: sys}, Day: day, Source: SystemSeed, Ref: ref}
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
// clock. The result is deterministic for a given input; output order never
// depends on evidence row order.
func ComputeApplicability(in ApplicabilityInput) Applicability {
	mainNames := mainSpaceNameSet(in.MainSpaceNames)
	corr := replayApplicabilityCorrections(in.Corrections)

	app := Applicability{
		ID:        strings.TrimSpace(in.ID),
		Citations: buildCitations(in.Evidence, seedCitationIfAny(in.Seed)...),
	}
	app.Place = computePlace(in, corr, mainNames)
	app.Actor = computeActor(in, corr)
	app.Time = computeTime(in)
	return app
}

func seedCitationIfAny(seed *entry.SeedInfo) []Citation {
	if seed == nil || strings.TrimSpace(seed.Source) == "" {
		return nil
	}
	return []Citation{seedCitation(seed)}
}

// mainSpaceNameSet builds the normalized set of space slugs that denote the
// main conversation space. An empty caller list falls back to ["main"]; the
// unstamped empty coordinate is handled separately as the default origin.
func mainSpaceNameSet(names []string) map[string]bool {
	out := map[string]bool{}
	for _, n := range names {
		if k := normCoord(n); k != "" {
			out[k] = true
		}
	}
	if len(out) == 0 {
		out[defaultMainSpace] = true
	}
	return out
}

// isMainConversationEvidence reports whether an evidence row is a main
// dialogue origin: an S1 assistant chat in a direct-human session with no
// workspace stamp and a space that is either unstamped or one of the
// caller-configured main space names (ruling R4③).
func isMainConversationEvidence(ev entry.Evidence, mainNames map[string]bool) bool {
	if strings.TrimSpace(ev.Source) != entry.SrcAssistant {
		return false
	}
	if ev.SessionClass != entry.SessionDirectHuman {
		return false
	}
	if strings.TrimSpace(ev.Workspace) != "" {
		return false
	}
	space := normCoord(ev.Space)
	return space == "" || mainNames[space]
}

func computePlace(in ApplicabilityInput, corr correctionState, mainNames map[string]bool) PlaceApplicability {
	p := PlaceApplicability{
		Value:           TriUnstated,
		LimitedTo:       []Place{},
		UsedAt:          []Place{},
		NotApplicableAt: dedupPlaces(placeMapValues(corr.placeExcluded)),
		WidenedTo:       dedupPlaces(placeMapValues(corr.placeWidened)),
		Basis:           []string{},
	}
	p.ExcludeAll = corr.placeExcludeAll
	p.Basis = append(p.Basis, corr.basis...)

	// Origin places from evidence and the seed source. These alone derive the
	// system attached to bare scope nodes; correction targets never pollute
	// scopeSystem (ruling R5).
	origins := make([]Place, 0, len(in.Evidence)+1)
	for _, ev := range in.Evidence {
		origins = append(origins, evidenceUsedPlace(ev, mainNames))
	}
	if in.Seed != nil && strings.TrimSpace(in.Seed.Source) != "" {
		origins = append(origins, Place{System: seedOriginSystem(in.Seed)})
	}
	systems := map[string]bool{}
	for _, o := range origins {
		if k := normCoord(o.System); k != "" {
			systems[k] = true
		}
	}
	scopeSystem := ""
	if len(systems) == 1 {
		for s := range systems {
			scopeSystem = s
		}
	}

	used := append([]Place{}, origins...)
	for _, w := range p.WidenedTo {
		used = append(used, w)
	}

	baseNodes := make([]Place, 0)
	basis := make([]string, 0)
	baseUnlimited := false

	for _, sc := range in.Scopes {
		switch strings.TrimSpace(sc.Kind) {
		case entry.ScopeGlobal:
			if in.LegacyDefaultGlobal {
				// Old default fill: indistinguishable from "nothing written"
				// at the persisted layer; do not declare unlimited (R1/U1).
				basis = append(basis, "legacy_default_global_is_unstated")
			} else {
				baseUnlimited = true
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
				// citation only (design 3.3, R1).
				used = append(used, node)
				basis = append(basis, "person_fact_scope_as_citation")
			} else {
				baseNodes = append(baseNodes, node)
				basis = append(basis, "project_scope")
			}
		case entry.ScopeRuntime:
			// A runtime names an assistant product; coarse actor roles are
			// carried by AddressedActors/SessionClass, and machine/tool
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
		baseUnlimited = true
		basis = append(basis, "person_fact_place_unlimited")
	}

	switch strings.TrimSpace(in.Reach) {
	case entry.ReachOneOff:
		// The extraction read "only this one occasion": bind to the specific
		// evidence task/session nodes that carry a unit coordinate.
		basis = append(basis, "reach_one_off_task")
		if !in.PersonFact {
			for _, ev := range in.Evidence {
				if node := evidencePlace(ev); node.Task != "" {
					baseNodes = append(baseNodes, node)
				}
			}
		}
	case entry.ReachProject:
		// "Within one project": bind to the distinct project coordinates on
		// the evidence rows. R2: rows without a workspace resolve no node.
		basis = append(basis, "reach_project")
		if !in.PersonFact {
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
					baseNodes = append(baseNodes, bare)
				}
			}
		}
	case entry.ReachCrossProject:
		// Breadth/frequency reading only (R1): recorded, never a bound.
		basis = append(basis, "reach_cross_project_claim")
	case entry.ReachEveryTurn:
		// "Every turn" is the extraction's trigger-frequency reading, not a
		// place claim (R1): basis only, never unlimited.
		basis = append(basis, "reach_every_turn_frequency_only")
	}

	if corr.placeUnlimited {
		baseUnlimited = true
		basis = append(basis, "direct_user_everywhere_correction")
	}

	p.UsedAt = dedupPlaces(used)
	p.Basis = sortedUniqueStrings(append(p.Basis, basis...))

	baseNodes = dedupPlaces(baseNodes)
	switch {
	case baseUnlimited:
		// R1 invariant: an unlimited reading carries no binding nodes.
		p.Value = TriUnlimited
		p.LimitedTo = []Place{}
	case len(baseNodes) > 0:
		// R2: limited only when at least one concrete binding node resolved.
		p.Value = TriLimited
		merged := make([]Place, 0, len(baseNodes)+len(p.WidenedTo))
		merged = append(merged, baseNodes...)
		merged = append(merged, p.WidenedTo...)
		p.LimitedTo = dedupPlaces(merged)
	default:
		p.Value = TriUnstated
		p.LimitedTo = []Place{}
	}

	p.SystemUnknown = placeSetHasEmptySystem(p.LimitedTo, p.NotApplicableAt, p.WidenedTo, p.UsedAt)
	return p
}

func computeActor(in ApplicabilityInput, corr correctionState) ActorApplicability {
	a := ActorApplicability{
		Value:      TriUnstated,
		LimitedTo:  []ActorRole{},
		SeenAt:     []ActorRole{},
		Excluded:  sortedUniqueRoles(actorMapKeys(corr.actorExcluded)),
		WidenedTo: sortedUniqueRoles(actorMapKeys(corr.actorWidened)),
		Basis:      []string{},
	}
	a.ExcludeAll = corr.actorExcludeAll

	seen := make([]ActorRole, 0, len(in.Evidence))
	for _, ev := range in.Evidence {
		if role, ok := ActorFromSessionClass(ev.SessionClass); ok {
			seen = append(seen, role)
		}
	}
	a.SeenAt = sortedUniqueRoles(seen)

	baseRoles := sortedUniqueRoles(in.AddressedActors)
	if len(baseRoles) > 0 {
		// R3: active actor correction widens join the allowed role set.
		merged := make([]ActorRole, 0, len(baseRoles)+len(a.WidenedTo))
		merged = append(merged, baseRoles...)
		merged = append(merged, a.WidenedTo...)
		a.LimitedTo = sortedUniqueRoles(merged)
		a.Value = TriLimited
		a.Basis = append(a.Basis, "sentence_addressee")
	} else if len(a.WidenedTo) > 0 {
		// Growth on an unstated actor dimension is recorded but does not by
		// itself declare a role limit (symmetric with place growth).
		a.Basis = append(a.Basis, "actor_correction_widen_growth")
	}
	if corr.actorUnlimited {
		a.Value = TriUnlimited
		a.LimitedTo = []ActorRole{}
		a.Basis = append(a.Basis, "direct_user_all_actors_correction")
	}
	a.Basis = sortedUniqueStrings(a.Basis)
	return a
}

func computeTime(in ApplicabilityInput) TimeApplicability {
	t := TimeApplicability{Basis: []string{}}
	basis := make([]string, 0)
	hasBound := false

	eff := &entry.ValidTime{}
	if in.Vt != nil {
		*eff = *in.Vt
		if strings.TrimSpace(in.Vt.F) != "" || strings.TrimSpace(in.Vt.T) != "" {
			hasBound = true
			basis = append(basis, "valid_time_block")
		}
	}
	if in.Seed != nil {
		if d := strings.TrimSpace(in.Seed.Effective); d != "" && strings.TrimSpace(eff.F) == "" {
			eff.F = d
			hasBound = true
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
		hasBound = true
		basis = append(basis, "todo_end_reference")
	}

	if strings.TrimSpace(eff.F) == "" && strings.TrimSpace(eff.T) == "" {
		t.Vt = nil
	} else {
		// Keep the supplied precision (possibly empty); settle.Valid derives
		// precision from the bounds itself (S2: no duplicate precision logic).
		t.Vt = eff
	}

	switch {
	case hasBound:
		t.Value = TriLimited
	case in.TimeUnlimitedStated:
		t.Value = TriUnlimited
		basis = append(basis, "direct_user_long_term")
	default:
		t.Value = TriUnstated
	}
	t.Basis = sortedUniqueStrings(basis)
	return t
}

// ApplicabilityFromEntry projects a persisted entry into the pure input.
// legacyDefaultGlobal must be true when the entry's global scope is the old
// default fill rather than an explicit claim; the persisted entry does not
// record that distinction (E1 open point U1, owned by E6). A nil entry yields
// a safe empty input (with the caller's flags/corrections) instead of panicking
// (M6). Legacy entries without the envelope Vt block but with the older
// ValidFrom/ValidTo fields are projected into a ValidTime so their expiry is
// still honored (M6).
func ApplicabilityFromEntry(e *entry.Entry, legacyDefaultGlobal bool, corrections []ApplicabilityCorrection) ApplicabilityInput {
	in := ApplicabilityInput{
		LegacyDefaultGlobal: legacyDefaultGlobal,
		Corrections:         corrections,
	}
	if e == nil {
		return in
	}
	in.ID = e.ID
	in.Scopes = e.Scopes
	in.PersonFact = entry.SelfFact(e) || e.MemoryClass == entry.ClassCoreProfile
	in.Evidence = e.Evidence
	in.Seed = e.Seed
	if e.Vt != nil {
		in.Vt = e.Vt
	} else if strings.TrimSpace(e.ValidFrom) != "" || strings.TrimSpace(e.ValidTo) != "" {
		in.Vt = &entry.ValidTime{
			F: strings.TrimSpace(e.ValidFrom),
			T: strings.TrimSpace(e.ValidTo),
		}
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
// set (ruling M4①):
//
//   - an explicit main-conversation origin (S1 + direct_human + unstamped or
//     configured main space + no workspace) projects to the system top root,
//     so it can evidence the main occasion and wrap same-system projects;
//   - a row carrying a space/project stamp projects to that location anchor
//     (the exact unit ref stays in Citation coordinates);
//   - any other unlocated row (S3/S5/S8/S11 without space/workspace) keeps
//     its unit ref as the task coordinate so it never masquerades as the
//     system root and cannot silently suppress citations across the system.
func evidenceUsedPlace(ev entry.Evidence, mainNames map[string]bool) Place {
	sys := SystemOfSource(ev.Source, ev.Ref)
	space := strings.TrimSpace(ev.Space)
	project := strings.TrimSpace(ev.Workspace)
	if isMainConversationEvidence(ev, mainNames) {
		if normCoord(space) == defaultMainSpace {
			space = ""
		}
		return Place{System: sys}
	}
	if space == "" && project == "" {
		return Place{System: sys, Task: strings.TrimSpace(ev.Ref)}
	}
	return Place{System: sys, Space: space, Project: project}
}

// buildCitations returns the deduplicated, deterministically ordered
// citation coordinates of the evidence rows plus optional extra origins (the
// seed citation).
func buildCitations(evs []entry.Evidence, extra ...Citation) []Citation {
	out := make([]Citation, 0, len(evs)+len(extra))
	seen := map[string]bool{}
	add := func(c Citation) {
		key := strings.Join([]string{c.Source, c.Ref, c.Day, strconv.Itoa(c.N)}, "\x1f")
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, c)
	}
	for _, ev := range evs {
		add(Citation{
			System: strings.TrimSpace(SystemOfSource(ev.Source, ev.Ref)),
			Place:  evidencePlace(ev),
			Day:    strings.TrimSpace(ev.Day),
			Source: strings.TrimSpace(ev.Source),
			Ref:    strings.TrimSpace(ev.Ref),
			N:      ev.N,
		})
	}
	for _, c := range extra {
		add(c)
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

// normCoord is the fingerprint-grade normalization for place/role coordinates:
// trimmed, case-folded and whitespace-collapsed. Display values are preserved
// on the structs; keys and comparisons use the normalized form.
func normCoord(s string) string {
	return strings.Join(strings.Fields(strings.ToLower(strings.TrimSpace(s))), " ")
}

// normalizeActorRole normalizes a caller-supplied actor role for comparison.
func normalizeActorRole(r ActorRole) ActorRole {
	return ActorRole(normCoord(string(r)))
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

// placeDisplayLess gives a deterministic order among case/whitespace variants
// of the same canonical place so the chosen display value never depends on
// input slice order (S3).
func placeDisplayLess(a, b Place) bool {
	ka := strings.Join([]string{a.System, a.Space, a.Project, a.Task}, "\x1f")
	kb := strings.Join([]string{b.System, b.Space, b.Project, b.Task}, "\x1f")
	return ka < kb
}

// dedupPlaces deduplicates places by canonical key and returns them sorted by
// key. Among casing variants it keeps the lexicographically smallest raw
// representation, making output bytes independent of input order.
func dedupPlaces(ps []Place) []Place {
	seen := map[string]int{}
	out := make([]Place, 0, len(ps))
	for _, p := range ps {
		if placeEmpty(p) {
			continue
		}
		k := placeKey(p)
		if idx, ok := seen[k]; ok {
			if placeDisplayLess(p, out[idx]) {
				out[idx] = p
			}
			continue
		}
		seen[k] = len(out)
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return placeKey(out[i]) < placeKey(out[j]) })
	return out
}

func placeSetHasEmptySystem(sets ...[]Place) bool {
	for _, set := range sets {
		for _, p := range set {
			if normCoord(p.System) == "" {
				return true
			}
		}
	}
	return false
}

func placeHasConcreteCoordinate(ps []Place) bool {
	for _, p := range ps {
		if normCoord(p.Space) != "" || normCoord(p.Project) != "" || normCoord(p.Task) != "" {
			return true
		}
	}
	return false
}

func sortedUniqueRoles(rs []ActorRole) []ActorRole {
	seen := map[ActorRole]bool{}
	out := make([]ActorRole, 0, len(rs))
	for _, r := range rs {
		r = normalizeActorRole(r)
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
