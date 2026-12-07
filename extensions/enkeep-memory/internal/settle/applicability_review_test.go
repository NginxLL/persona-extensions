package settle

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/nwverse/persona-extensions/extensions/enkeep-memory/internal/entry"
)

// This file pins the E1 review findings M1-M6 and suggestions S1-S4 with
// synthetic English inputs only. Every review "trigger input" is reproduced
// and the post-ruling output is asserted.

func reviewSession(place Place, main bool, actor ActorRole, now string) SessionFacts {
	return SessionFacts{Place: place, MainConversation: main, Actor: actor, Now: now}
}

func reviewPersonaProject(project string) Place {
	return Place{System: SystemPersona, Project: project}
}

// TestReviewM1ReachEveryTurnNeverWidensPlace pins ruling R1: the every_turn
// frequency reading and cross-project breadth never make Place unlimited;
// unlimited has exactly three paths and always carries an empty LimitedTo.
func TestReviewM1ReachEveryTurnNeverWidensPlace(t *testing.T) {
	// A: legacy default global + every_turn + legacy evidence: the default
	// global protection must survive the frequency reading.
	a := ComputeApplicability(ApplicabilityInput{
		ID:                  "m1-a",
		Scopes:              []entry.Scope{{Kind: entry.ScopeGlobal}},
		LegacyDefaultGlobal: true,
		Reach:               entry.ReachEveryTurn,
		Evidence: []entry.Evidence{{
			Source: "legacy-archive", Ref: "archive/m1-a", Day: "2026-11-20",
		}},
	})
	if a.Place.Value != TriUnstated {
		t.Fatalf("M1-A value=%q, want unstated (basis=%v)", a.Place.Value, a.Place.Basis)
	}
	if !containsString(a.Place.Basis, "reach_every_turn_frequency_only") {
		t.Errorf("M1-A basis=%v missing frequency-only trace", a.Place.Basis)
	}
	got := Match(a, reviewSession(Place{System: SystemPersona}, true, ActorMain, "2026-12-06"))
	if !got.Shown || !got.Cite || !strings.Contains(got.CitationNote, "legacy-archive") {
		t.Errorf("M1-A main match: shown=%v cite=%v note=%q reason=%q", got.Shown, got.Cite, got.CitationNote, got.Reason)
	}

	// B: explicit project scope + every_turn must stay project-limited.
	b := ComputeApplicability(ApplicabilityInput{
		ID:     "m1-b",
		Scopes: []entry.Scope{{Kind: entry.ScopeProject, Name: "project-alpha"}},
		Reach:  entry.ReachEveryTurn,
		Evidence: []entry.Evidence{{
			Source: entry.SrcAssistant, Ref: "chats/m1-b", Day: "2026-12-01",
			Who: entry.WhoSelf, Role: "user", SessionClass: entry.SessionDirectHuman, Workspace: "project-alpha",
		}},
	})
	if b.Place.Value != TriLimited || len(b.Place.LimitedTo) != 1 {
		t.Fatalf("M1-B value=%q limited=%+v, want limited with one node", b.Place.Value, b.Place.LimitedTo)
	}
	if got := Match(b, reviewSession(reviewPersonaProject("project-beta"), false, ActorMain, "2026-12-06")); got.Shown || got.Reason != HidePlaceMismatch {
		t.Errorf("M1-B beta: shown=%v reason=%q want place_mismatch", got.Shown, got.Reason)
	}
	if got := Match(b, reviewSession(reviewPersonaProject("project-alpha"), false, ActorMain, "2026-12-06")); !got.Shown {
		t.Errorf("M1-B alpha should show: %s", got.Detail)
	}
	if got := Match(b, reviewSession(Place{System: "legacy-platform", Project: "project-alpha"}, false, ActorMain, "2026-12-06")); got.Shown || got.Reason != HidePlaceMismatch {
		t.Errorf("M1-B cross-system same project name: shown=%v reason=%q", got.Shown, got.Reason)
	}

	// C: explicit non-default global + every_turn is unlimited with empty set.
	c := ComputeApplicability(ApplicabilityInput{
		ID:     "m1-c",
		Scopes: []entry.Scope{{Kind: entry.ScopeGlobal}},
		Reach:  entry.ReachEveryTurn,
	})
	if c.Place.Value != TriUnlimited || len(c.Place.LimitedTo) != 0 {
		t.Fatalf("M1-C value=%q limited=%+v, want unlimited with empty LimitedTo", c.Place.Value, c.Place.LimitedTo)
	}
	if got := Match(c, reviewSession(reviewPersonaProject("project-beta"), false, ActorMain, "2026-12-06")); !got.Shown || got.Cite {
		t.Errorf("M1-C unlimited: shown=%v cite=%v", got.Shown, got.Cite)
	}

	// D: person fact with imported workspace + project reach: unlimited and
	// no binding nodes; the workspace survives only in UsedAt.
	d := ComputeApplicability(ApplicabilityInput{
		ID:         "m1-d",
		PersonFact: true,
		Scopes:     []entry.Scope{{Kind: entry.ScopeProject, Name: "old-ws"}},
		Reach:      entry.ReachProject,
		Evidence: []entry.Evidence{{
			Source: entry.SrcAssistant, Ref: "chats/m1-d", Day: "2026-11-12", Workspace: "old-ws",
		}},
	})
	if d.Place.Value != TriUnlimited || len(d.Place.LimitedTo) != 0 {
		t.Fatalf("M1-D value=%q limited=%+v", d.Place.Value, d.Place.LimitedTo)
	}
	if !containsPlace(d.Place.UsedAt, Place{System: SystemPersona, Project: "old-ws"}) {
		t.Errorf("M1-D UsedAt=%+v missing old-ws citation", d.Place.UsedAt)
	}
	if got := Match(d, reviewSession(Place{System: SystemPersona}, true, ActorMain, "2026-12-06")); !got.Shown {
		t.Errorf("M1-D person fact should show in main: %s", got.Reason)
	}
}

// TestReviewM2UnresolvedReachStaysUnstated pins ruling R2: a reach reading
// that cannot land on a concrete place/role keeps the dimension unstated with
// a basis trace, instead of producing an empty limited set.
func TestReviewM2UnresolvedReachStaysUnstated(t *testing.T) {
	// ReachProject with no workspace stamp.
	p := ComputeApplicability(ApplicabilityInput{
		ID:    "m2-place",
		Reach: entry.ReachProject,
		Evidence: []entry.Evidence{{
			Source: entry.SrcAssistant, Ref: "chats/1", Day: "2026-12-01",
		}},
	})
	if p.Place.Value != TriUnstated || len(p.Place.LimitedTo) != 0 {
		t.Fatalf("M2 place value=%q limited=%+v, want unstated/empty", p.Place.Value, p.Place.LimitedTo)
	}
	if !containsString(p.Place.Basis, "reach_project") {
		t.Errorf("M2 basis=%v missing reach_project", p.Place.Basis)
	}
	got := Match(p, reviewSession(reviewPersonaProject("project-beta"), false, ActorMain, "2026-12-06"))
	if !got.Shown || !got.Cite || !strings.Contains(got.CitationNote, "chats/1") {
		t.Errorf("M2 unresolved reach must show with citation: shown=%v cite=%v note=%q", got.Shown, got.Cite, got.CitationNote)
	}

	// ReachOneOff with no unit ref resolves no task node.
	oneOff := ComputeApplicability(ApplicabilityInput{
		ID:       "m2-oneoff",
		Reach:    entry.ReachOneOff,
		Evidence: []entry.Evidence{{Source: entry.SrcAssistant, Day: "2026-12-01"}},
	})
	if oneOff.Place.Value != TriUnstated {
		t.Errorf("M2 one-off value=%q, want unstated", oneOff.Place.Value)
	}

	// Cross-project is basis-only.
	cross := ComputeApplicability(ApplicabilityInput{ID: "m2-cross", Reach: entry.ReachCrossProject})
	if cross.Place.Value != TriUnstated || !containsString(cross.Place.Basis, "reach_cross_project_claim") {
		t.Errorf("M2 cross value=%q basis=%v", cross.Place.Value, cross.Place.Basis)
	}

	// Blank addressed actors normalize to no role limit.
	actors := ComputeApplicability(ApplicabilityInput{
		ID:              "m2-actor",
		AddressedActors: []ActorRole{"", "  "},
	})
	if actors.Actor.Value != TriUnstated || len(actors.Actor.LimitedTo) != 0 {
		t.Fatalf("M2 actor value=%q limited=%+v", actors.Actor.Value, actors.Actor.LimitedTo)
	}
}

// TestReviewM3OrderedCorrectionStateMachine pins ruling R3 and the M3 fixes:
// append-order override, revocation chains, limited-entry widening and the
// actor dimension closed loop.
func TestReviewM3OrderedCorrectionStateMachine(t *testing.T) {
	alphaBase := func() ApplicabilityInput {
		return ApplicabilityInput{
			ID:     "m3-limited",
			Scopes: []entry.Scope{{Kind: entry.ScopeProject, Name: "project-alpha"}},
			Evidence: []entry.Evidence{{
				Source: entry.SrcAssistant, Ref: "chats/m3", Day: "2026-12-01", Workspace: "project-alpha",
			}},
		}
	}
	beta := reviewPersonaProject("project-beta")
	gamma := reviewPersonaProject("project-gamma")

	// 1. HereToo on a limited entry widens the allowed set.
	widen := alphaBase()
	widen.Corrections = []ApplicabilityCorrection{{
		ID: "w1", Type: ApplicabilityHereToo, Dimension: CorrectionDimensionPlace,
		Place: &Place{System: SystemPersona, Project: "project-beta"},
	}}
	wApp := ComputeApplicability(widen)
	if wApp.Place.Value != TriLimited || !containsPlace(wApp.Place.LimitedTo, beta) {
		t.Fatalf("M3.1 limited=%+v want alpha+beta", wApp.Place.LimitedTo)
	}
	if got := Match(wApp, reviewSession(beta, false, ActorMain, "2026-12-06")); !got.Shown {
		t.Errorf("M3.1 beta must be widened in: %s %s", got.Reason, got.Detail)
	}
	// Revoking the widen restores the hide.
	widenRevoked := widen
	widenRevoked.Corrections = append(append([]ApplicabilityCorrection{}, widen.Corrections...),
		ApplicabilityCorrection{ID: "w2", Type: ApplicabilityRevoke, Revokes: "w1"})
	wrApp := ComputeApplicability(widenRevoked)
	if containsPlace(wrApp.Place.LimitedTo, beta) {
		t.Fatalf("M3.1 after revoke LimitedTo=%+v still has beta", wrApp.Place.LimitedTo)
	}
	if got := Match(wrApp, reviewSession(beta, false, ActorMain, "2026-12-06")); got.Shown || got.Reason != HidePlaceMismatch {
		t.Errorf("M3.1 beta after revoke: shown=%v reason=%q want place_mismatch", got.Shown, got.Reason)
	}

	// 2. Same target: narrow then widen -> later widen lifts exclusion.
	orderNW := ComputeApplicability(ApplicabilityInput{Corrections: []ApplicabilityCorrection{
		{ID: "n1", Type: ApplicabilityNotHere, Dimension: CorrectionDimensionPlace, Place: &beta},
		{ID: "h1", Type: ApplicabilityHereToo, Dimension: CorrectionDimensionPlace, Place: &beta},
	}})
	if len(orderNW.Place.NotApplicableAt) != 0 {
		t.Errorf("M3.2 narrow-then-widen exclusions=%+v want empty", orderNW.Place.NotApplicableAt)
	}
	if got := Match(orderNW, reviewSession(beta, false, ActorMain, "2026-12-06")); !got.Shown {
		t.Errorf("M3.2 beta should show after later widen: %s", got.Reason)
	}

	// 3. Same target: widen then narrow -> later narrow excludes.
	orderWN := ComputeApplicability(ApplicabilityInput{Corrections: []ApplicabilityCorrection{
		{ID: "h1", Type: ApplicabilityHereToo, Dimension: CorrectionDimensionPlace, Place: &beta},
		{ID: "n1", Type: ApplicabilityNotHere, Dimension: CorrectionDimensionPlace, Place: &beta},
	}})
	if !containsPlace(orderWN.Place.NotApplicableAt, beta) {
		t.Errorf("M3.3 exclusions=%+v want beta", orderWN.Place.NotApplicableAt)
	}
	if got := Match(orderWN, reviewSession(beta, false, ActorMain, "2026-12-06")); got.Shown || got.Reason != HidePlaceCorrected {
		t.Errorf("M3.3 beta after later narrow: shown=%v reason=%q", got.Shown, got.Reason)
	}

	// 4. R3 order one: local B exclusion then direct global everywhere clears it.
	globalAfterLocal := ComputeApplicability(ApplicabilityInput{Corrections: []ApplicabilityCorrection{
		{ID: "n1", Type: ApplicabilityNotHere, Dimension: CorrectionDimensionPlace, Place: &beta},
		{ID: "g1", Type: ApplicabilityHereToo, Dimension: CorrectionDimensionPlace, All: true, DirectUser: true},
	}})
	if globalAfterLocal.Place.Value != TriUnlimited || len(globalAfterLocal.Place.NotApplicableAt) != 0 {
		t.Fatalf("M3.4 value=%q exclusions=%+v want unlimited/empty", globalAfterLocal.Place.Value, globalAfterLocal.Place.NotApplicableAt)
	}
	if got := Match(globalAfterLocal, reviewSession(beta, false, ActorMain, "2026-12-06")); !got.Shown {
		t.Errorf("M3.4 B must be cleared by later global widen: %s", got.Reason)
	}
	if got := Match(globalAfterLocal, reviewSession(gamma, false, ActorMain, "2026-12-06")); !got.Shown {
		t.Errorf("M3.4 C should show: %s", got.Reason)
	}

	// 5. R3 order two: direct global everywhere then local B exclusion persists.
	localAfterGlobal := ComputeApplicability(ApplicabilityInput{Corrections: []ApplicabilityCorrection{
		{ID: "g1", Type: ApplicabilityHereToo, Dimension: CorrectionDimensionPlace, All: true, DirectUser: true},
		{ID: "n1", Type: ApplicabilityNotHere, Dimension: CorrectionDimensionPlace, Place: &beta},
	}})
	if localAfterGlobal.Place.Value != TriUnlimited || !containsPlace(localAfterGlobal.Place.NotApplicableAt, beta) {
		t.Fatalf("M3.5 value=%q exclusions=%+v want unlimited with B excluded", localAfterGlobal.Place.Value, localAfterGlobal.Place.NotApplicableAt)
	}
	if got := Match(localAfterGlobal, reviewSession(beta, false, ActorMain, "2026-12-06")); got.Shown || got.Reason != HidePlaceCorrected {
		t.Errorf("M3.5 B must stay excluded: shown=%v reason=%q", got.Shown, got.Reason)
	}
	if got := Match(localAfterGlobal, reviewSession(gamma, false, ActorMain, "2026-12-06")); !got.Shown {
		t.Errorf("M3.5 C should show: %s", got.Reason)
	}

	// 6. Revoke a narrow correction restores the place.
	revokedNarrow := ComputeApplicability(ApplicabilityInput{Corrections: []ApplicabilityCorrection{
		{ID: "n1", Type: ApplicabilityNotHere, Dimension: CorrectionDimensionPlace, Place: &beta},
		{ID: "r1", Type: ApplicabilityRevoke, Revokes: "n1"},
	}})
	if len(revokedNarrow.Place.NotApplicableAt) != 0 {
		t.Errorf("M3.6 exclusions=%+v want empty after revoke", revokedNarrow.Place.NotApplicableAt)
	}
	if got := Match(revokedNarrow, reviewSession(beta, false, ActorMain, "2026-12-06")); !got.Shown {
		t.Errorf("M3.6 beta should show after revoke: %s", got.Reason)
	}

	// 7. Revoke of a revoke restores the original exclusion.
	revokeOfRevoke := ComputeApplicability(ApplicabilityInput{Corrections: []ApplicabilityCorrection{
		{ID: "n1", Type: ApplicabilityNotHere, Dimension: CorrectionDimensionPlace, Place: &beta},
		{ID: "r1", Type: ApplicabilityRevoke, Revokes: "n1"},
		{ID: "r2", Type: ApplicabilityRevoke, Revokes: "r1"},
	}})
	if !containsPlace(revokeOfRevoke.Place.NotApplicableAt, beta) {
		t.Errorf("M3.7 exclusions=%+v want beta restored", revokeOfRevoke.Place.NotApplicableAt)
	}
	if got := Match(revokeOfRevoke, reviewSession(beta, false, ActorMain, "2026-12-06")); got.Shown || got.Reason != HidePlaceCorrected {
		t.Errorf("M3.7 beta should be excluded again: shown=%v reason=%q", got.Shown, got.Reason)
	}

	// 8. A revoke written before its target has no effect.
	earlyRevoke := ComputeApplicability(ApplicabilityInput{Corrections: []ApplicabilityCorrection{
		{ID: "r0", Type: ApplicabilityRevoke, Revokes: "n1"},
		{ID: "n1", Type: ApplicabilityNotHere, Dimension: CorrectionDimensionPlace, Place: &beta},
	}})
	if !containsPlace(earlyRevoke.Place.NotApplicableAt, beta) {
		t.Errorf("M3.8 early revoke must not cancel later event: exclusions=%+v", earlyRevoke.Place.NotApplicableAt)
	}

	// 9. Actor dimension: HereToo widens a worker-limited entry to leader.
	actorApp := ComputeApplicability(ApplicabilityInput{
		AddressedActors: []ActorRole{ActorWorker},
		Corrections: []ApplicabilityCorrection{{
			ID: "aw1", Type: ApplicabilityHereToo, Dimension: CorrectionDimensionActor, Actor: ActorLeader,
		}},
	})
	if actorApp.Actor.Value != TriLimited || !roleIn(ActorLeader, actorApp.Actor.LimitedTo) || !roleIn(ActorWorker, actorApp.Actor.LimitedTo) {
		t.Fatalf("M3.9 actor limited=%+v want worker+leader", actorApp.Actor.LimitedTo)
	}
	if got := Match(actorApp, reviewSession(Place{System: SystemPersona}, false, ActorLeader, "2026-12-06")); !got.Shown {
		t.Errorf("M3.9 leader session should show: %s", got.Detail)
	}

	// 10. Actor same-target order overrides.
	actorNW := ComputeApplicability(ApplicabilityInput{Corrections: []ApplicabilityCorrection{
		{ID: "an1", Type: ApplicabilityNotHere, Dimension: CorrectionDimensionActor, Actor: ActorLeader},
		{ID: "ah1", Type: ApplicabilityHereToo, Dimension: CorrectionDimensionActor, Actor: ActorLeader},
	}})
	if roleIn(ActorLeader, actorNW.Actor.Excluded) {
		t.Errorf("M3.10 narrow-then-widen actor excluded=%+v", actorNW.Actor.Excluded)
	}
	if got := Match(actorNW, reviewSession(Place{System: SystemPersona}, false, ActorLeader, "2026-12-06")); !got.Shown {
		t.Errorf("M3.10 leader should show after widen: %s", got.Reason)
	}
	actorWN := ComputeApplicability(ApplicabilityInput{Corrections: []ApplicabilityCorrection{
		{ID: "ah1", Type: ApplicabilityHereToo, Dimension: CorrectionDimensionActor, Actor: ActorLeader},
		{ID: "an1", Type: ApplicabilityNotHere, Dimension: CorrectionDimensionActor, Actor: ActorLeader},
	}})
	if !roleIn(ActorLeader, actorWN.Actor.Excluded) {
		t.Errorf("M3.10 widen-then-narrow actor excluded=%+v want leader", actorWN.Actor.Excluded)
	}
	if got := Match(actorWN, reviewSession(Place{System: SystemPersona}, false, ActorLeader, "2026-12-06")); got.Shown || got.Reason != HideActorCorrected {
		t.Errorf("M3.10 leader after narrow: shown=%v reason=%q", got.Shown, got.Reason)
	}

	// 11. Direct global actor widening is unlimited with empty role set.
	actorGlobal := ComputeApplicability(ApplicabilityInput{
		AddressedActors: []ActorRole{ActorWorker},
		Corrections: []ApplicabilityCorrection{{
			ID: "ag1", Type: ApplicabilityHereToo, Dimension: CorrectionDimensionActor, All: true, DirectUser: true,
		}},
	})
	if actorGlobal.Actor.Value != TriUnlimited || len(actorGlobal.Actor.LimitedTo) != 0 {
		t.Fatalf("M3.11 actor value=%q limited=%+v", actorGlobal.Actor.Value, actorGlobal.Actor.LimitedTo)
	}
	if got := Match(actorGlobal, reviewSession(Place{System: SystemPersona}, false, ActorLeader, "2026-12-06")); !got.Shown {
		t.Errorf("M3.11 any actor should show: %s", got.Reason)
	}

	// 12. Global place narrow followed by a concrete widen lifts the global
	// exclusion only at the widened target (ordered override principle).
	globalNarrowLocalWiden := ComputeApplicability(ApplicabilityInput{Corrections: []ApplicabilityCorrection{
		{ID: "na", Type: ApplicabilityNotHere, Dimension: CorrectionDimensionPlace, All: true},
		{ID: "hb", Type: ApplicabilityHereToo, Dimension: CorrectionDimensionPlace, Place: &beta},
	}})
	if !globalNarrowLocalWiden.Place.ExcludeAll || !containsPlace(globalNarrowLocalWiden.Place.WidenedTo, beta) {
		t.Fatalf("M3.12 ExcludeAll=%v widened=%+v", globalNarrowLocalWiden.Place.ExcludeAll, globalNarrowLocalWiden.Place.WidenedTo)
	}
	if got := Match(globalNarrowLocalWiden, reviewSession(beta, false, ActorMain, "2026-12-06")); !got.Shown {
		t.Errorf("M3.12 B should be lifted by later widen: %s", got.Reason)
	}
	if got := Match(globalNarrowLocalWiden, reviewSession(gamma, false, ActorMain, "2026-12-06")); got.Shown || got.Reason != HidePlaceCorrected {
		t.Errorf("M3.12 C must stay globally excluded: shown=%v reason=%q", got.Shown, got.Reason)
	}
}

// TestReviewM4PlaceGeometry pins the geometry fixes and rulings R4①-⑤.
func TestReviewM4PlaceGeometry(t *testing.T) {
	// 1. An unlocated S3 row keeps its unit task coordinate and must not
	//    suppress the citation across the system like a main root.
	unlocated := ComputeApplicability(ApplicabilityInput{
		ID: "m4-1",
		Evidence: []entry.Evidence{{
			Source: entry.SrcAgent, Ref: "agents/1", Day: "2026-12-02", SessionClass: entry.SessionDispatchedTask,
		}},
	})
	if len(unlocated.Place.UsedAt) != 1 || unlocated.Place.UsedAt[0].Task != "agents/1" {
		t.Fatalf("M4.1 UsedAt=%+v want task coordinate agents/1", unlocated.Place.UsedAt)
	}
	got := Match(unlocated, reviewSession(reviewPersonaProject("project-beta"), false, ActorWorker, "2026-12-06"))
	if !got.Shown || !got.Cite {
		t.Fatalf("M4.1 unlocated agent evidence must cite: shown=%v cite=%v", got.Shown, got.Cite)
	}

	// 2. Space bridge: evidence with Space+Project matches sessions that omit
	//    Space (project-only or a task under the project) -> no citation.
	spaced := ComputeApplicability(ApplicabilityInput{
		ID: "m4-2",
		Evidence: []entry.Evidence{{
			Source: entry.SrcAssistant, Ref: "chats/m4-2", Day: "2026-12-01",
			Space: "work", Workspace: "project-alpha",
		}},
	})
	for name, sess := range map[string]SessionFacts{
		"project-only": {Place: Place{System: SystemPersona, Project: "project-alpha"}, Now: "2026-12-06"},
		"project-task": {Place: Place{System: SystemPersona, Project: "project-alpha", Task: "chats/task-1"}, Now: "2026-12-06"},
		"same-space":   {Place: Place{System: SystemPersona, Space: "work", Project: "project-alpha"}, Now: "2026-12-06"},
	} {
		got := Match(spaced, sess)
		if !got.Shown || got.Cite {
			t.Errorf("M4.2 %s: shown=%v cite=%v note=%q want evidenced here", name, got.Shown, got.Cite, got.CitationNote)
		}
	}
	gotOther := Match(spaced, reviewSession(reviewPersonaProject("project-beta"), false, ActorMain, "2026-12-06"))
	if !gotOther.Shown || !gotOther.Cite || !strings.Contains(gotOther.CitationNote, "project-alpha") {
		t.Errorf("M4.2 beta: shown=%v cite=%v note=%q", gotOther.Shown, gotOther.Cite, gotOther.CitationNote)
	}

	// 3. A space+project correction exclusion covers a lower task whose session
	//    omits Space (missing middle level does not break containment).
	excl := ComputeApplicability(ApplicabilityInput{Corrections: []ApplicabilityCorrection{{
		ID: "x1", Type: ApplicabilityNotHere, Dimension: CorrectionDimensionPlace,
		Place: &Place{System: SystemPersona, Space: "work", Project: "project-alpha"},
	}}})
	for _, sess := range []SessionFacts{
		reviewSession(Place{System: SystemPersona, Project: "project-alpha", Task: "chats/t1"}, false, ActorWorker, "2026-12-06"),
		reviewSession(Place{System: SystemPersona, Space: "work", Project: "project-alpha", Task: "chats/t2"}, false, ActorWorker, "2026-12-06"),
	} {
		got := Match(excl, sess)
		if got.Shown || got.Reason != HidePlaceCorrected {
			t.Errorf("M4.3 exclusion must cover descendants: shown=%v reason=%q", got.Shown, got.Reason)
		}
	}
	if got := Match(excl, reviewSession(reviewPersonaProject("project-beta"), false, ActorMain, "2026-12-06")); !got.Shown {
		t.Errorf("M4.3 unrelated project should show: %s", got.Reason)
	}

	// 4. Main conversation carrying a configured space name still matches a
	//    constraint that names a business space (main checks system only).
	mainSpaceApp := ComputeApplicability(ApplicabilityInput{
		ID:    "m4-4",
		Reach: entry.ReachProject,
		Evidence: []entry.Evidence{{
			Source: entry.SrcAssistant, Ref: "chats/m4-4", Day: "2026-12-01",
			Space: "work", Workspace: "project-alpha",
		}},
		MainSpaceNames: []string{"main"},
	})
	if !containsPlace(mainSpaceApp.Place.LimitedTo, Place{System: SystemPersona, Space: "work", Project: "project-alpha"}) {
		t.Fatalf("M4.4 LimitedTo=%+v want space+project node", mainSpaceApp.Place.LimitedTo)
	}
	mainWithSpace := reviewSession(Place{System: SystemPersona, Space: "main"}, true, ActorMain, "2026-12-06")
	if got := Match(mainSpaceApp, mainWithSpace); !got.Shown {
		t.Errorf("M4.4 main with space=main must match same-system constraint: %s", got.Detail)
	}

	// 5. A non-main system-only coarse session against a concrete constraint is
	//    carried with place_unverified (R4④), not treated as the system root.
	coarse := reviewSession(Place{System: SystemPersona}, false, ActorBackground, "2026-12-06")
	gotCoarse := Match(mainSpaceApp, coarse)
	if !gotCoarse.Shown || !gotCoarse.PlaceUnverified {
		t.Errorf("M4.5 coarse session: shown=%v unverified=%v want shown+mark", gotCoarse.Shown, gotCoarse.PlaceUnverified)
	}

	// 6. Empty session system: unknown -> carry + mark (R4⑤).
	emptySys := reviewSession(Place{}, false, ActorMain, "2026-12-06")
	gotEmpty := Match(mainSpaceApp, emptySys)
	if !gotEmpty.Shown || !gotEmpty.PlaceUnverified {
		t.Errorf("M4.6 empty session system: shown=%v unverified=%v", gotEmpty.Shown, gotEmpty.PlaceUnverified)
	}

	// 7. A constraint with an empty system is unknown: no exclusion, mark.
	unknownConstraint := ComputeApplicability(ApplicabilityInput{
		ID:     "m4-7",
		Scopes: []entry.Scope{{Kind: entry.ScopeProject, Name: "old-ws"}},
	})
	if !unknownConstraint.Place.SystemUnknown {
		t.Fatal("M4.7 expected Place.SystemUnknown for empty-system scope")
	}
	gotUC := Match(unknownConstraint, reviewSession(reviewPersonaProject("project-alpha"), false, ActorMain, "2026-12-06"))
	if !gotUC.Shown || !gotUC.PlaceUnverified {
		t.Errorf("M4.7 empty-system constraint: shown=%v unverified=%v", gotUC.Shown, gotUC.PlaceUnverified)
	}

	// 8. Cross-system same project name stays a hard mismatch.
	cross := ComputeApplicability(ApplicabilityInput{
		Scopes: []entry.Scope{{Kind: entry.ScopeProject, Name: "project-alpha"}},
		Evidence: []entry.Evidence{{
			Source: "legacy-archive", Ref: "archive/m4-8", Day: "2026-11-18", Workspace: "project-alpha",
		}},
	})
	if got := Match(cross, reviewSession(reviewPersonaProject("project-alpha"), false, ActorMain, "2026-12-06")); got.Shown || got.Reason != HidePlaceMismatch {
		t.Errorf("M4.8 cross-system same name: shown=%v reason=%q", got.Shown, got.Reason)
	}

	// 9. Both sides name different spaces at the same project: conflict.
	spaceConflict := ComputeApplicability(ApplicabilityInput{Corrections: []ApplicabilityCorrection{{
		ID: "sc1", Type: ApplicabilityNotHere, Dimension: CorrectionDimensionPlace,
		Place: &Place{System: SystemPersona, Space: "work", Project: "project-alpha"},
	}}})
	conflictSess := reviewSession(Place{System: SystemPersona, Space: "life", Project: "project-alpha"}, false, ActorMain, "2026-12-06")
	if got := Match(spaceConflict, conflictSess); !got.Shown {
		t.Errorf("M4.9 different named spaces must not be excluded: %s", got.Reason)
	}
}

// TestReviewM5SeedOnlyOrigins pins ruling R5: seed-only entries keep their
// origin as system/citation, the seed and evidence spellings of one archive
// share one system key, and case is normalized.
func TestReviewM5SeedOnlyOrigins(t *testing.T) {
	// 1. Seed-only project scope must carry the seed system and stay isolated
	//    from the persona main conversation (no leak).
	seedProject := ComputeApplicability(ApplicabilityInput{
		ID:     "m5-1",
		Scopes: []entry.Scope{{Kind: entry.ScopeProject, Name: "old-ws"}},
		Seed:   &entry.SeedInfo{Source: "legacy-archive", ID: "r1", Kind: "rule", Confirmed: "2026-11-10"},
	})
	if len(seedProject.Place.LimitedTo) != 1 || seedProject.Place.LimitedTo[0].System != "legacy-archive" {
		t.Fatalf("M5.1 LimitedTo=%+v want legacy-archive/old-ws", seedProject.Place.LimitedTo)
	}
	if got := Match(seedProject, reviewSession(Place{System: SystemPersona}, true, ActorMain, "2026-12-06")); got.Shown || got.Reason != HidePlaceMismatch {
		t.Errorf("M5.1 seed-only old workspace in main: shown=%v reason=%q", got.Shown, got.Reason)
	}

	// 2. Seed-only legacy global default: unstated but with the origin citation.
	seedGlobal := ComputeApplicability(ApplicabilityInput{
		ID:                  "m5-2",
		Scopes:              []entry.Scope{{Kind: entry.ScopeGlobal}},
		LegacyDefaultGlobal: true,
		Seed:                &entry.SeedInfo{Source: "legacy-archive", ID: "r2", Kind: "rule", Confirmed: "2026-11-10"},
	})
	if seedGlobal.Place.Value != TriUnstated || len(seedGlobal.Citations) != 1 {
		t.Fatalf("M5.2 value=%q citations=%+v", seedGlobal.Place.Value, seedGlobal.Citations)
	}
	if seedGlobal.Citations[0].System != "legacy-archive" {
		t.Errorf("M5.2 citation system=%q want legacy-archive", seedGlobal.Citations[0].System)
	}
	got := Match(seedGlobal, reviewSession(Place{System: SystemPersona}, true, ActorMain, "2026-12-06"))
	if !got.Shown || !got.Cite || !strings.Contains(got.CitationNote, "legacy-archive") {
		t.Errorf("M5.2 main match: shown=%v cite=%v note=%q", got.Shown, got.Cite, got.CitationNote)
	}

	// 3. seed/<origin> ref and <origin> source spellings unify to one key;
	//    no "seed:" prefix may appear in the JSON output.
	unified := ComputeApplicability(ApplicabilityInput{
		ID:     "m5-3",
		Scopes: []entry.Scope{{Kind: entry.ScopeProject, Name: "old-ws"}},
		Seed:   &entry.SeedInfo{Source: "legacy-archive", ID: "r1", Kind: "rule", Confirmed: "2026-11-10"},
		Evidence: []entry.Evidence{
			{Source: "seed", Ref: "seed/legacy-archive/r1", Day: "2026-11-10"},
			{Source: "legacy-archive", Ref: "archive/ws-1", Day: "2026-11-18", Workspace: "old-ws"},
		},
	})
	b, err := json.Marshal(unified)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "seed:") {
		t.Errorf("M5.3 output still contains split seed: key: %s", b)
	}
	if !containsPlace(unified.Place.LimitedTo, Place{System: "legacy-archive", Project: "old-ws"}) {
		t.Errorf("M5.3 LimitedTo=%+v want unified legacy-archive node", unified.Place.LimitedTo)
	}

	// 4. Seed source case is normalized.
	seedCase := ComputeApplicability(ApplicabilityInput{
		ID:   "m5-4",
		Seed: &entry.SeedInfo{Source: "Legacy-Archive", ID: "r3", Confirmed: "2026-11-10"},
	})
	if len(seedCase.Citations) != 1 || seedCase.Citations[0].System != "legacy-archive" {
		t.Errorf("M5.4 citation=%+v want normalized legacy-archive", seedCase.Citations)
	}
}

// TestReviewM6TimeValueAndAdapter pins ruling R6 and the M6 adapter fixes.
func TestReviewM6TimeValueAndAdapter(t *testing.T) {
	empty := ComputeApplicability(ApplicabilityInput{})
	if empty.Time.Value != TriUnstated {
		t.Errorf("M6 empty time value=%q want unstated", empty.Time.Value)
	}
	withEnd := ComputeApplicability(ApplicabilityInput{Vt: &entry.ValidTime{T: "2026-11-30", P: entry.VTPrecDay}})
	if withEnd.Time.Value != TriLimited {
		t.Errorf("M6 vt end value=%q want limited", withEnd.Time.Value)
	}
	withTodo := ComputeApplicability(ApplicabilityInput{TodoEnd: &TodoEndRef{TodoID: "t1"}})
	if withTodo.Time.Value != TriLimited {
		t.Errorf("M6 todo ref value=%q want limited", withTodo.Time.Value)
	}
	lastingOnly := ComputeApplicability(ApplicabilityInput{Horizon: entry.HorizonLasting})
	if lastingOnly.Time.Value != TriUnstated || lastingOnly.Time.RoughHorizon != entry.HorizonLasting {
		t.Errorf("M6 model lasting must not unlimited: value=%q horizon=%q", lastingOnly.Time.Value, lastingOnly.Time.RoughHorizon)
	}
	directLong := ComputeApplicability(ApplicabilityInput{TimeUnlimitedStated: true, Horizon: entry.HorizonLasting})
	if directLong.Time.Value != TriUnlimited {
		t.Errorf("M6 direct long-term value=%q want unlimited", directLong.Time.Value)
	}
	// Unlimited time never expires even far in the future.
	if got := Match(directLong, reviewSession(Place{System: SystemPersona}, true, ActorMain, "2099-01-01")); !got.Shown {
		t.Errorf("M6 unlimited time must not expire: %s", got.Reason)
	}

	// Nil entry adapter is safe and yields a computable empty input.
	nilIn := ApplicabilityFromEntry(nil, true, nil)
	nilApp := ComputeApplicability(nilIn)
	if nilApp.Place.Value != TriUnstated || nilApp.Actor.Value != TriUnstated || nilApp.Time.Value != TriUnstated {
		t.Fatalf("M6 nil adapter produced non-unstated readings: %+v %+v %+v", nilApp.Place.Value, nilApp.Actor.Value, nilApp.Time.Value)
	}

	// Legacy entry with only the old ValidTo field still expires.
	oldValidTo := ApplicabilityFromEntry(&entry.Entry{ID: "old", ValidTo: "2026-11-30"}, false, nil)
	if oldValidTo.Vt == nil || oldValidTo.Vt.T != "2026-11-30" {
		t.Fatalf("M6 old ValidTo not projected: %+v", oldValidTo.Vt)
	}
	oldApp := ComputeApplicability(oldValidTo)
	if got := Match(oldApp, reviewSession(Place{System: SystemPersona}, true, ActorMain, "2026-12-06")); got.Shown || got.Reason != HideExpired {
		t.Errorf("M6 old ValidTo expiry: shown=%v reason=%q", got.Shown, got.Reason)
	}

	// Valid-from in the future: the start bound is not yet covered.
	futureFrom := ComputeApplicability(ApplicabilityInput{Vt: &entry.ValidTime{F: "2026-12-31", P: entry.VTPrecDay}})
	if got := Match(futureFrom, reviewSession(Place{System: SystemPersona}, true, ActorMain, "2026-12-06")); got.Shown || got.Reason != HideExpired {
		t.Errorf("M6 future F: shown=%v reason=%q want expired", got.Shown, got.Reason)
	}
}

// TestReviewS1ActorNormalizationAndUnknown pins S1 and ruling R7.
func TestReviewS1ActorNormalizationAndUnknown(t *testing.T) {
	app := ComputeApplicability(ApplicabilityInput{AddressedActors: []ActorRole{ActorWorker}})
	for _, raw := range []ActorRole{" Worker ", "WORKER", "worker"} {
		got := Match(app, reviewSession(Place{System: SystemPersona}, false, raw, "2026-12-06"))
		if !got.Shown {
			t.Errorf("S1 actor %q normalized should match worker: %s", raw, got.Detail)
		}
	}
	unknown := Match(app, reviewSession(Place{System: SystemPersona}, false, "", "2026-12-06"))
	if !unknown.Shown || !unknown.ActorUnverified {
		t.Errorf("R7 empty actor: shown=%v unverified=%v want shown+mark", unknown.Shown, unknown.ActorUnverified)
	}
}

// TestReviewS3DeterministicDisplayAndCitationsCopy pins S3.
func TestReviewS3DeterministicDisplayAndCitationsCopy(t *testing.T) {
	mk := func(order []entry.Evidence) Applicability {
		return ComputeApplicability(ApplicabilityInput{ID: "s3", Evidence: order})
	}
	evUpperFirst := []entry.Evidence{
		{Source: entry.SrcAssistant, Ref: "chats/a", Day: "2026-12-01", Workspace: "Project-Alpha"},
		{Source: entry.SrcAssistant, Ref: "chats/b", Day: "2026-12-01", Workspace: "project-alpha"},
	}
	evLowerFirst := []entry.Evidence{evUpperFirst[1], evUpperFirst[0]}
	b1, _ := json.Marshal(mk(evUpperFirst))
	b2, _ := json.Marshal(mk(evLowerFirst))
	if !bytes.Equal(b1, b2) {
		t.Fatalf("S3 casing/order changed bytes:\n%s\n%s", b1, b2)
	}

	app := ComputeApplicability(ApplicabilityInput{
		ID: "s3-copy",
		Evidence: []entry.Evidence{{Source: entry.SrcAssistant, Ref: "chats/c", Day: "2026-12-01", Workspace: "project-alpha"}},
	})
	got := Match(app, reviewSession(reviewPersonaProject("project-alpha"), false, ActorMain, "2026-12-06"))
	if len(got.Citations) != 1 {
		t.Fatalf("S3 citations len=%d", len(got.Citations))
	}
	got.Citations[0].Ref = "MUTATED-BY-CALLER"
	if app.Citations[0].Ref == "MUTATED-BY-CALLER" {
		t.Fatal("S3 MatchResult.Citations aliases the Applicability citations slice")
	}
}

// TestReviewS4BlindSpots covers the remaining S4-mandated gaps.
func TestReviewS4BlindSpots(t *testing.T) {
	// Multiple non-correction sightings at distinct places never promote the
	// unstated place value to unlimited.
	multi := ComputeApplicability(ApplicabilityInput{
		ID: "s4-multi",
		Evidence: []entry.Evidence{
			{Source: entry.SrcAssistant, Ref: "chats/1", Day: "2026-12-01", Workspace: "project-alpha"},
			{Source: entry.SrcAssistant, Ref: "chats/2", Day: "2026-12-02", Workspace: "project-beta"},
			{Source: entry.SrcAssistant, Ref: "chats/3", Day: "2026-12-03", Workspace: "project-gamma"},
		},
	})
	if multi.Place.Value != TriUnstated || len(multi.Place.UsedAt) != 3 {
		t.Fatalf("S4 multi-sighting value=%q used=%+v", multi.Place.Value, multi.Place.UsedAt)
	}

	// All:true without DirectUser must not promote a limited or unstated read.
	lowGradeGlobal := ComputeApplicability(ApplicabilityInput{
		Scopes:      []entry.Scope{{Kind: entry.ScopeProject, Name: "project-alpha"}},
		Corrections: []ApplicabilityCorrection{{ID: "g", Type: ApplicabilityHereToo, All: true}},
	})
	if lowGradeGlobal.Place.Value != TriLimited || containsString(lowGradeGlobal.Place.Basis, "place_global_here_too_not_direct") == false {
		t.Errorf("S4 low-grade global on limited: value=%q basis=%v", lowGradeGlobal.Place.Value, lowGradeGlobal.Place.Basis)
	}
	lowGradeUnstated := ComputeApplicability(ApplicabilityInput{
		Corrections: []ApplicabilityCorrection{{ID: "g", Type: ApplicabilityHereToo, All: true}},
	})
	if lowGradeUnstated.Place.Value != TriUnstated {
		t.Errorf("S4 low-grade global on unstated: value=%q want unstated", lowGradeUnstated.Place.Value)
	}

	// Completely empty input computes and matches without panic and is stable.
	emptyApp := ComputeApplicability(ApplicabilityInput{})
	eb, err := json.Marshal(emptyApp)
	if err != nil {
		t.Fatal(err)
	}
	emptyMatch := Match(emptyApp, SessionFacts{Now: "2026-12-06"})
	if !emptyMatch.Shown || emptyMatch.Cite || len(emptyMatch.Citations) != 0 {
		t.Errorf("S4 empty match: %+v", emptyMatch)
	}
	eb2, _ := json.Marshal(ComputeApplicability(ApplicabilityInput{}))
	if !bytes.Equal(eb, eb2) {
		t.Fatal("S4 empty input not byte-stable")
	}

	// Person fact with no evidence still gets the unlimited place reading.
	personOnly := ComputeApplicability(ApplicabilityInput{PersonFact: true})
	if personOnly.Place.Value != TriUnlimited {
		t.Errorf("S4 person-only value=%q want unlimited", personOnly.Place.Value)
	}
}

func containsString(ss []string, want string) bool {
	for _, s := range ss {
		if s == want {
			return true
		}
	}
	return false
}
