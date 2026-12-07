package settle

import (
	"strings"
)

// This file is the E1 applicability correction replay. It is the pure,
// append-order state machine behind ComputeApplicability: correction events
// are replayed in log order with revocation chains resolved first, mirroring
// the tombstone replay in settle.go (buildTombstoneState) rather than
// accumulating independent slices. The persisted JSONL codec and the two new
// correction event kinds are owned by the later E6 package; this type is the
// deterministic input E1 computes over.

// CorrectionDimension selects which applicability dimension a correction
// event targets. Every correction must name one dimension; events without an
// explicit dimension are inferred from their target fields (Place -> place,
// Actor -> actor, an All event with no target defaults to place).
type CorrectionDimension string

const (
	// CorrectionDimensionPlace targets the where dimension.
	CorrectionDimensionPlace CorrectionDimension = "place"
	// CorrectionDimensionActor targets the who-is-doing dimension.
	CorrectionDimensionActor CorrectionDimension = "actor"
)

// ApplicabilityCorrectionType is the kind of one applicability correction.
type ApplicabilityCorrectionType string

const (
	// ApplicabilityNotHere is the user's "this is not said/applicable here"
	// correction: the target joins the active exclusion set.
	ApplicabilityNotHere ApplicabilityCorrectionType = "not_applicable_here"
	// ApplicabilityHereToo is the user's "this applies here too" correction:
	// the target joins the active growth/allowed set and lifts a prior
	// exclusion for the same target.
	ApplicabilityHereToo ApplicabilityCorrectionType = "applies_here_too"
	// ApplicabilityRevoke cancels an earlier correction identified by
	// Revokes. A revoke only affects events that precede it; a revoke that is
	// itself revoked by a later effective revoke does not take effect.
	ApplicabilityRevoke ApplicabilityCorrectionType = "revoke_applicability"
)

// ApplicabilityCorrection is one correction event for one entry.
type ApplicabilityCorrection struct {
	ID   string                      `json:"id"`
	At   string                      `json:"at,omitempty"`
	Type ApplicabilityCorrectionType `json:"type"`
	// Dimension is the targeted dimension. Empty means infer from Place/Actor.
	Dimension CorrectionDimension `json:"dimension,omitempty"`
	// Revokes is the ID of an earlier event a Revoke event cancels.
	Revokes string `json:"revokes,omitempty"`
	// Place is the place-dimension target (a node on the place line).
	Place *Place `json:"place,omitempty"`
	// Actor is the actor-dimension target.
	Actor ActorRole `json:"actor,omitempty"`
	// All targets the whole dimension (every place or every actor).
	All bool `json:"all,omitempty"`
	// DirectUser marks the line as the user's own direct statement (C1-grade
	// evidence). Only a direct global "it is the same everywhere" widening
	// raises the dimension value to unlimited; a low-grade global widening is
	// recorded as basis only.
	DirectUser bool `json:"direct_user,omitempty"`
}

// correctionState is the folded active effect of a correction log. Maps are
// keyed by canonical coordinates/roles so same-target overrides collapse
// deterministically; slices are emitted sorted by the caller.
type correctionState struct {
	placeExcluded   map[string]Place
	placeWidened    map[string]Place
	placeExcludeAll bool
	placeUnlimited  bool

	actorExcluded   map[ActorRole]bool
	actorWidened    map[ActorRole]bool
	actorExcludeAll bool
	actorUnlimited  bool

	// basis carries deterministic audit codes from low-grade/ignored events.
	basis []string
}

func newCorrectionState() correctionState {
	return correctionState{
		placeExcluded: map[string]Place{},
		placeWidened:  map[string]Place{},
		actorExcluded: map[ActorRole]bool{},
		actorWidened:  map[ActorRole]bool{},
	}
}

// correctionDimension resolves the explicit dimension or infers it from the
// event's target fields.
func correctionDimension(e ApplicabilityCorrection) CorrectionDimension {
	switch strings.TrimSpace(string(e.Dimension)) {
	case string(CorrectionDimensionPlace):
		return CorrectionDimensionPlace
	case string(CorrectionDimensionActor):
		return CorrectionDimensionActor
	}
	if e.Actor != "" {
		return CorrectionDimensionActor
	}
	return CorrectionDimensionPlace
}

// resolveRevokedIDs returns the IDs of events whose effects are cancelled by
// an effective Revoke. The scan runs backwards so revoke chains
// (revoke of a revoke) resolve in the right order: a Revoke that is itself
// in the revoked set when reached has been cancelled by a later effective
// Revoke and therefore does not cancel its own target. A Revoke only cancels
// a target whose event precedes it in the log.
func resolveRevokedIDs(events []ApplicabilityCorrection) map[string]bool {
	indexByID := make(map[string]int, len(events))
	for i, e := range events {
		if id := strings.TrimSpace(e.ID); id != "" {
			indexByID[id] = i
		}
	}
	revoked := map[string]bool{}
	for i := len(events) - 1; i >= 0; i-- {
		e := events[i]
		if e.Type != ApplicabilityRevoke {
			continue
		}
		rid := strings.TrimSpace(e.ID)
		if rid != "" && revoked[rid] {
			// This revoke was itself cancelled by a later effective revoke.
			continue
		}
		target := strings.TrimSpace(e.Revokes)
		if target == "" {
			continue
		}
		ti, ok := indexByID[target]
		if !ok || ti >= i {
			// Unknown target or a revoke written before its target: no effect.
			continue
		}
		revoked[target] = true
	}
	return revoked
}

// replayApplicabilityCorrections folds the active events in append order.
// Later events override earlier ones for the same target: a concrete
// HereToo lifts a prior NotHere at the same place/actor; a concrete NotHere
// removes a prior HereToo widening; a direct global HereToo clears prior
// local exclusions and sets the dimension unlimited; a global NotHere sets
// the whole-dimension exclusion until a later overriding event.
func replayApplicabilityCorrections(events []ApplicabilityCorrection) correctionState {
	st := newCorrectionState()
	revoked := resolveRevokedIDs(events)

	for _, e := range events {
		if id := strings.TrimSpace(e.ID); id != "" && revoked[id] {
			continue
		}
		dim := correctionDimension(e)
		switch e.Type {
		case ApplicabilityNotHere:
			if dim == CorrectionDimensionActor {
				if e.All {
					st.actorExcludeAll = true
					continue
				}
				if r := normalizeActorRole(e.Actor); r != "" {
					st.actorExcluded[r] = true
					delete(st.actorWidened, r)
				}
				continue
			}
			if e.All {
				st.placeExcludeAll = true
				continue
			}
			if e.Place != nil {
				k := placeKey(*e.Place)
				st.placeExcluded[k] = *e.Place
				delete(st.placeWidened, k)
			}

		case ApplicabilityHereToo:
			if dim == CorrectionDimensionActor {
				if e.All {
					if e.DirectUser {
						st.actorUnlimited = true
						st.actorExcludeAll = false
						st.actorExcluded = map[ActorRole]bool{}
					} else {
						st.basis = append(st.basis, "actor_global_here_too_not_direct")
					}
					continue
				}
				if r := normalizeActorRole(e.Actor); r != "" {
					delete(st.actorExcluded, r)
					st.actorWidened[r] = true
				}
				continue
			}
			if e.All {
				if e.DirectUser {
					st.placeUnlimited = true
					st.placeExcludeAll = false
					st.placeExcluded = map[string]Place{}
				} else {
					st.basis = append(st.basis, "place_global_here_too_not_direct")
				}
				continue
			}
			if e.Place != nil {
				k := placeKey(*e.Place)
				delete(st.placeExcluded, k)
				st.placeWidened[k] = *e.Place
			}

		case ApplicabilityRevoke:
			// Revocation effects are resolved by resolveRevokedIDs; the
			// revoke event itself has no scope transition.
		}
	}

	st.basis = sortedUniqueStrings(st.basis)
	return st
}

func placeMapValues(m map[string]Place) []Place {
	out := make([]Place, 0, len(m))
	for _, p := range m {
		out = append(out, p)
	}
	return out
}

func actorMapKeys(m map[ActorRole]bool) []ActorRole {
	out := make([]ActorRole, 0, len(m))
	for r := range m {
		out = append(out, r)
	}
	return out
}
