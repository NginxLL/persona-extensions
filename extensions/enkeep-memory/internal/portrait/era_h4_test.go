package portrait

import (
	"strings"
	"testing"
	"time"

	"github.com/nwverse/persona-extensions/extensions/enkeep-memory/internal/entry"
	"github.com/nwverse/persona-extensions/extensions/enkeep-memory/internal/store"
)

// Metric 7 (portrait half, design §5.7 row ⑥): historical persona entries stay in the
// built Portrait with a past-era marker (future timeline context) but never reach the
// ExportView/Standing exits or the deterministic bio, so old roles cannot overwrite the
// user's current identity fields. All fixtures are synthetic English.
func TestH4Metric7_PortraitCurrentFieldsNotOverwrittenByHistory(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	st := &store.State{Entries: map[string]*entry.Entry{}}

	current := &entry.Entry{
		ID: "h4-portrait-current", Facet: entry.Persona, Grain: entry.Action, Origin: entry.Behavior,
		Type: "role", Status: entry.Stable, Count: 2, Kinds: []string{entry.SrcChat, entry.SrcAssistant},
		First: "2026-03-01", Last: "2026-11-20",
		Text: "Synthetic current role: senior backend engineer on the recommendation platform team.",
		Evidence: []entry.Evidence{{
			Source: entry.SrcChat, Ref: "chats/cur-role", Day: "2026-11-20",
			Who: entry.WhoSelf, Role: "user", Authority: entry.AuthDirectSelfStatement,
			Quote: "I am a senior backend engineer working on the recommendation platform.",
			Era:   entry.EraCurrent,
		}},
	}
	old := &entry.Entry{
		ID: "h4-portrait-old", Facet: entry.Persona, Grain: entry.Action, Origin: entry.Behavior,
		Type: "role", Status: entry.Candidate,
		First: "2023-06-01", Last: "2023-06-01",
		Text: "Synthetic past role: junior graphic designer at a small studio.",
		Evidence: []entry.Evidence{{
			Source: entry.SrcChat, Ref: "chats/old-role", Day: "2023-06-01",
			Who: entry.WhoSelf, Role: "user", Authority: entry.AuthDirectSelfStatement,
			Quote: "I worked as a junior graphic designer at a small studio in 2023.",
			Era:   entry.EraHistory,
		}},
	}
	st.Entries[current.ID] = current
	st.Entries[old.ID] = old

	p := Build(st, BuildOptions{Lang: "en", Now: now})
	var sec *DimensionSection
	for i := range p.Sections {
		if p.Sections[i].Dimension == entry.PortraitDimIdentityStage {
			sec = &p.Sections[i]
		}
	}
	if sec == nil {
		t.Fatal("identity_stage section missing from portrait")
	}

	var curClaim, oldClaim *PortraitClaim
	curIdx, oldIdx := -1, -1
	for i := range sec.Claims {
		cl := &sec.Claims[i]
		switch {
		case strings.Contains(cl.Text, "senior backend engineer"):
			curClaim, curIdx = cl, i
		case strings.Contains(cl.Text, "junior graphic designer"):
			oldClaim, oldIdx = cl, i
		}
	}
	if curClaim == nil {
		t.Fatalf("current role claim missing from identity section: %+v", sec.Claims)
	}
	if oldClaim == nil {
		t.Fatalf("historical role claim must be retained in Build for timeline context: %+v", sec.Claims)
	}
	if !oldClaim.Historical {
		t.Error("historical claim must carry the Historical marker")
	}
	if curClaim.Historical {
		t.Error("current claim must not be marked Historical")
	}
	if oldClaim.Status != entry.PortraitStatusProposed {
		t.Errorf("history direct-self claim status = %s, want proposed (settle caps the entry)", oldClaim.Status)
	}
	// The confirmed current claim ranks ahead of the historical proposed claim.
	if curIdx > oldIdx {
		t.Errorf("current claim at index %d must rank before historical at %d", curIdx, oldIdx)
	}

	// The exits snapshot carries zero historical claims and no old-role wording.
	view := p.ExportView()
	for _, ec := range view.Claims {
		if strings.Contains(ec.Text, "graphic designer") {
			t.Fatalf("old role leaked into ExportView claim: %q", ec.Text)
		}
	}
	if strings.Contains(view.BioOverview, "graphic designer") {
		t.Fatalf("old role leaked into BioOverview: %q", view.BioOverview)
	}
	if !strings.Contains(view.BioOverview, "backend engineer") {
		t.Errorf("current role should feed the deterministic bio, got: %q", view.BioOverview)
	}

	// Standing core claims (Band 1B) exclude the historical claim.
	for _, cl := range p.StandingCoreClaims() {
		if cl.Historical || strings.Contains(cl.Text, "graphic designer") {
			t.Fatalf("historical claim in StandingCoreClaims: %+v", cl)
		}
	}

	// Defense in depth: even if a sealed entry were left at Stable status, the marker keeps
	// it out of every exits projection.
	old.Status = entry.Stable
	p2 := Build(st, BuildOptions{Lang: "en", Now: now})
	for _, ec := range p2.ExportView().Claims {
		if strings.Contains(ec.Text, "graphic designer") {
			t.Fatal("stable-status historical claim leaked into ExportView")
		}
	}
	for _, cl := range p2.StandingCoreClaims() {
		if strings.Contains(cl.Text, "graphic designer") {
			t.Fatal("stable-status historical claim leaked into StandingCoreClaims")
		}
	}
}

// A mixed claim lineage (historical duplicate merged with a current claim) is woken: the
// merged marker is false.
func TestH4PortraitMergeWakesHistoricalMarker(t *testing.T) {
	a := PortraitClaim{ID: "x", Dimension: entry.PortraitDimIdentityStage, Text: "same wording", Status: entry.PortraitStatusConfirmed, Historical: true}
	b := PortraitClaim{ID: "x", Dimension: entry.PortraitDimIdentityStage, Text: "same wording", Status: entry.PortraitStatusConfirmed, Historical: false}
	merged := mergeDuplicateClaims(a, b)
	if merged.Historical {
		t.Error("merging a historical claim with a current duplicate must clear Historical")
	}
	mergedOnlyHist := mergeDuplicateClaims(a, PortraitClaim{Historical: true})
	if !mergedOnlyHist.Historical {
		t.Error("merging two historical claims must keep Historical")
	}
}
