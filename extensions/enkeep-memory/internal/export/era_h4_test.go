package export

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/nwverse/persona-extensions/extensions/enkeep-memory/internal/entry"
	"github.com/nwverse/persona-extensions/extensions/enkeep-memory/internal/store"
)

// Metric 6 (design §7): the compiled standing/Band0/all resident exits contain zero
// era_closed entries. The fixtures are fully synthetic English text.
func TestH4Metric6_CompileExcludesEraClosed(t *testing.T) {
	dir := t.TempDir()
	st := &store.State{Entries: map[string]*entry.Entry{}, Contacts: map[string]*entry.Contact{}}

	current := ent("h4-exp-current", entry.Judgement, entry.Class,
		"Synthetic current rule: always run the privacy gate before merging a branch.")
	current.Evidence = []entry.Evidence{{Source: entry.SrcChat, Ref: "chats/cur-rule", Day: "2026-11-20", Era: entry.EraCurrent}}
	st.Entries[current.ID] = current

	hist := []struct {
		id   string
		f    entry.Facet
		g    entry.Grain
		text string
		cm   *entry.Commitment
	}{
		{"h4-exp-hist-j", entry.Judgement, entry.Class,
			"Synthetic old judgement: the 2023 team shipped changes without any review.", nil},
		{"h4-exp-hist-w", entry.Workflow, entry.Class,
			"Synthetic old workflow: weekly release builds were cut every Friday in 2024.", nil},
		{"h4-exp-hist-world", entry.World, entry.Action,
			"Synthetic old world fact: the previous office was located on Harbor Lane.",
			&entry.Commitment{From: entry.WhoSelf, To: "person:old-alice", What: "send the old keys", Due: "2024-02-01"}},
		{"h4-exp-hist-p", entry.Persona, entry.Class,
			"Synthetic old persona: the user was a junior graphic designer in 2023.", nil},
		{"h4-exp-hist-tools", entry.Tools, entry.Action,
			"Synthetic old tools note: the legacy build server ran on retired hardware.", nil},
	}
	for _, h := range hist {
		e := ent(h.id, h.f, h.g, h.text)
		e.Status = entry.Candidate
		e.Flags = []string{entry.FlagEraClosed}
		e.Commitment = h.cm
		e.Evidence = []entry.Evidence{{
			Source: entry.SrcChat, Ref: "chats/old-" + h.id, Day: "2024-01-01",
			Quote: h.text, Era: entry.EraHistory,
		}}
		st.Entries[e.ID] = e
		if Usable(st, e) {
			t.Errorf("%s: era_closed entry must fail the shared Usable gate", h.id)
		}
		// Band 0 secondary gate also rejects the sealed entry even with a durable flag.
		e.Flags = append(e.Flags, "durable")
		if reason := entry.Band0ExclusionReason(e); reason != entry.Band0ExcludeEraClosed {
			t.Errorf("%s: Band0 reason = %q, want %q", h.id, reason, entry.Band0ExcludeEraClosed)
		}
	}
	if !Usable(st, current) {
		t.Fatal("current stable entry must pass Usable")
	}

	if _, err := Compile(context.Background(), st, Options{
		Dir: dir, Model: &echo{}, Lang: "en", Loc: time.UTC,
		Now: func() time.Time { return now },
	}); err != nil {
		t.Fatalf("Compile: %v", err)
	}

	joined := ""
	for path, content := range allExits(t, dir) {
		joined += "\n" + content
		_ = path
	}
	for _, h := range hist {
		if strings.Contains(joined, h.text) {
			t.Errorf("era_closed text %q leaked into compiled exits", h.text)
		}
	}
	if !strings.Contains(joined, "privacy gate before merging") {
		t.Error("current entry text missing from compiled exits")
	}
}

// The export.Stable predicate itself still recognizes ordinary stable entries; the era
// exclusion lives in Usable so callers that only ask "settled?" keep legacy semantics.
func TestH4ExportStablePredicateUnchanged(t *testing.T) {
	e := ent("h4-stable", entry.Judgement, entry.Class, "ordinary stable rule")
	if !Stable(e) {
		t.Error("ordinary Stable entry must be export.Stable")
	}
	sealed := ent("h4-sealed", entry.Judgement, entry.Class, "sealed")
	sealed.Status = entry.Candidate
	sealed.Flags = []string{entry.FlagEraClosed}
	sealed.Evidence = []entry.Evidence{{Era: entry.EraHistory, Day: "2024-01-01"}}
	if Stable(sealed) {
		t.Error("candidate sealed entry must not count as export.Stable")
	}
}
