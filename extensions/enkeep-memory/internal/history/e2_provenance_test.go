package history

// E2 tests for the history-archive provenance addition. Fully synthetic English
// data only; no model calls. They pin:
//
//   - RawEntry.provenance is optional and round-trips through the monthly gzip
//     archive; archive lines written by older binaries (no provenance field)
//     still decode with a nil block and all original fields;
//   - the write-point helper derives the same four dimensions and the same
//     source-code vocabulary as the live lane (with the architecture-local
//     mirror of curate.unitCode), and reads space/tags through the production
//     KB adapter's kbsrc.DecodeMeta;
//   - a plain test KB (no raw meta port) degrades to the derivable system code.

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/nwverse/persona-extensions/extensions/enkeep-memory/internal/entry"
	"github.com/nwverse/persona-extensions/extensions/enkeep-memory/internal/kbsrc"
	"github.com/nwverse/persona-extensions/extensions/enkeep-memory/internal/provenance"
	"github.com/nwverse/persona-extensions/extensions/enkeep-memory/internal/schema"
)

// TestE2RawEntryProvenanceArchiveRoundTrip appends one legacy-shape line and one
// E2 line with a provenance block, then streams the month back.
func TestE2RawEntryProvenanceArchiveRoundTrip(t *testing.T) {
	arch, err := NewMonthlyRawArchive(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	const month = "2026-06"
	legacy := RawEntry{
		Key: "e2-legacy-key", Chat: "chats/synth-legacy", Day: "2026-06-01",
		At: "2026-06-01T08:00:00Z", Step: "daily", Text: `{"observations":[]}`,
	}
	freshProv := &schema.Provenance{System: "S8", Space: "synth-space", Workspace: "synth-ws", SessionClass: "direct_human"}
	fresh := RawEntry{
		Key: "e2-fresh-key", Chat: "chats/synth-fresh", Day: "2026-06-02",
		At: "2026-06-02T08:01:00Z", Step: "daily", Text: `{"observations":[]}`,
		Provenance: freshProv,
	}
	if err := arch.Append(month, legacy); err != nil {
		t.Fatalf("append legacy: %v", err)
	}
	if err := arch.Append(month, fresh); err != nil {
		t.Fatalf("append fresh: %v", err)
	}

	var got []RawEntry
	if err := arch.StreamMonth(month, func(e RawEntry) error {
		got = append(got, e)
		return nil
	}); err != nil {
		t.Fatalf("stream: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("len(entries) = %d, want 2", len(got))
	}
	if got[0].Key != legacy.Key || got[0].Provenance != nil {
		t.Fatalf("legacy row changed: %+v", got[0])
	}
	if !reflect.DeepEqual(got[1].Provenance, freshProv) {
		t.Fatalf("fresh provenance = %+v, want %+v", got[1], freshProv)
	}

	// Wire shape: the block appears only when set (omitempty keeps old lines byte-shaped).
	legacyJSON, _ := json.Marshal(legacy)
	if string(legacyJSON) != `{"key":"e2-legacy-key","chat":"chats/synth-legacy","day":"2026-06-01","at":"2026-06-01T08:00:00Z","step":"daily","text":"{\"observations\":[]}"}` {
		t.Fatalf("legacy wire shape changed: %s", legacyJSON)
	}
	freshJSON, _ := json.Marshal(fresh)
	if !strings.Contains(string(freshJSON), `"provenance":{"system":"S8","space":"synth-space","workspace":"synth-ws","session_class":"direct_human"}`) {
		t.Fatalf("fresh wire JSON missing provenance block: %s", freshJSON)
	}

	// A literal archive line written by an older binary decodes unchanged.
	const oldLine = `{"key":"e2-old","chat":"chats/synth-old","day":"2026-06-01","at":"2026-06-01T08:00:00Z","step":"daily","text":"{\"observations\":[]}"}`
	var old RawEntry
	if err := json.Unmarshal([]byte(oldLine), &old); err != nil {
		t.Fatal(err)
	}
	if old.Provenance != nil || old.Key != "e2-old" || old.Chat != "chats/synth-old" ||
		old.Day != "2026-06-01" || old.Step != "daily" || old.Text != `{"observations":[]}` {
		t.Fatalf("old archive line decode mismatch: %+v", old)
	}
}

// TestE2ProvenanceSystemCodeStrict pins the ONE shared ref-prefix -> source
// code table (internal/provenance.SystemCodeStrict) used by both channels.
// Known prefixes map to the entry.Src* codes; bare chat ids normalize under
// chats (so a bare persona id is S1); empty/blank refs and slashed references
// with an unknown kind prefix return "" (RE2-2 strict: no guessing).
func TestE2ProvenanceSystemCodeStrict(t *testing.T) {
	cases := []struct {
		ref  string
		kind string
		want string
	}{
		{"chats/persona-synth-1", "", entry.SrcAssistant},
		{"persona-synth-1", "", entry.SrcAssistant}, // bare persona chat id
		{"agents/synth-agent-1", "", entry.SrcAgent},
		{"segments/synth-seg-1", "", entry.SrcTools},
		{"chats/synth-seg", "segments", entry.SrcTools}, // meta kind fallback
		{"asks/synth-ask-1", "", entry.SrcAsk},
		{"todos/synth-todo-1", "", entry.SrcTodo},
		{"about/synth-about", "", entry.SrcAbout},
		{"memory/synth-mem", "", entry.SrcMemory},
		{"recordings/synth-rec", "", entry.SrcRecording},
		{"ledger/synth-ledger", "", entry.SrcLedger},
		{"chats/synth-chat-dm", "", entry.SrcChat},
		{"synth-bare-chat", "", entry.SrcChat},
		{"", "", ""},                 // empty reference: unknown, no guess
		{"   ", "", ""},              // blank reference
		{"external/synth-x", "", ""}, // unknown prefixed kind: strict empty
		{"wechat/123", "", ""},       // unknown connector prefix
	}
	for _, tc := range cases {
		if got := provenance.SystemCodeStrict(tc.ref, tc.kind); got != tc.want {
			t.Errorf("SystemCodeStrict(%q,%q) = %q, want %q", tc.ref, tc.kind, got, tc.want)
		}
	}
}

// TestE2ArchiveProvenanceFallbackFakeKB: a KB port that is not the production
// adapter yields only the derivable system code; no error and no invented fields.
func TestE2ArchiveProvenanceFallbackFakeKB(t *testing.T) {
	deps := ExecDeps{KB: newFakeKB()}
	p := archiveProvenance(context.Background(), deps, QueueItem{Chat: "synth-chat-001", Day: "2026-06-01"})
	if p == nil {
		t.Fatal("provenance block is nil; system code is always derivable")
	}
	if p.System != entry.SrcChat || p.Space != "" || p.Workspace != "" || p.SessionClass != "" {
		t.Fatalf("fallback provenance = %+v, want only system S8", p)
	}
}

// TestE2ArchiveProvenanceFromAdapterMeta: the production adapter path decodes
// the same chat meta the live lane uses (kbsrc.DecodeMeta), including space and
// the workspace:/session_class: tags.
func TestE2ArchiveProvenanceFromAdapterMeta(t *testing.T) {
	root := t.TempDir()
	chatDir := filepath.Join(root, "chats", "eng-e2")
	if err := os.MkdirAll(filepath.Join(chatDir, "messages"), 0o700); err != nil {
		t.Fatal(err)
	}
	meta := `{
  "id": "eng-e2",
  "source": "synth-chat-source",
  "kind": "dm",
  "name": "Synthetic E2 English DM",
  "space": "synth-space",
  "tags": ["workspace:synth-ws", "session_class:direct_human"],
  "messages": 1,
  "last_at": "2026-06-01T08:00:00Z"
}
`
	if err := os.WriteFile(filepath.Join(chatDir, "meta.json"), []byte(meta), 0o600); err != nil {
		t.Fatal(err)
	}
	fx, err := kbsrc.LoadFixture(root)
	if err != nil {
		t.Fatal(err)
	}
	adapter := NewKBSourceAdapter(fx)
	deps := ExecDeps{KB: adapter}
	p := archiveProvenance(context.Background(), deps, QueueItem{Chat: "eng-e2", Day: "2026-06-01"})
	want := &schema.Provenance{
		System:       entry.SrcChat,
		Space:        "synth-space",
		Workspace:    "synth-ws",
		SessionClass: string(entry.SessionDirectHuman),
	}
	if !reflect.DeepEqual(p, want) {
		t.Fatalf("adapter provenance = %+v, want %+v", p, want)
	}
}

// TestE2HistoryInputProvenanceMatchesArchiveRow verifies the supervisor-ruled
// E2 wiring for the history lane: the model input for a fresh historical unit
// carries the same provenance block the archive row stores, both from the one
// shared archiveProvenance source (the same four dimensions the live lane
// stamps on evidence) — no third caliber.
func TestE2HistoryInputProvenanceMatchesArchiveRow(t *testing.T) {
	root := t.TempDir()
	chatDir := filepath.Join(root, "chats", "eng-e2")
	if err := os.MkdirAll(filepath.Join(chatDir, "messages"), 0o700); err != nil {
		t.Fatal(err)
	}
	meta := `{
  "id": "eng-e2",
  "source": "synth-source",
  "kind": "dm",
  "name": "Synthetic E2 English DM",
  "space": "synth-space",
  "tags": ["workspace:synth-ws", "session_class:direct_human"],
  "messages": 1,
  "last_at": "2026-06-01T08:00:00Z"
}
`
	if err := os.WriteFile(filepath.Join(chatDir, "meta.json"), []byte(meta), 0o600); err != nil {
		t.Fatal(err)
	}
	fx, err := kbsrc.LoadFixture(root)
	if err != nil {
		t.Fatal(err)
	}
	deps := ExecDeps{KB: NewKBSourceAdapter(fx)}
	item := QueueItem{Chat: "eng-e2", Day: "2026-06-01"}
	prov := archiveProvenance(context.Background(), deps, item)
	wantProv := &schema.Provenance{
		System:       entry.SrcChat,
		Space:        "synth-space",
		Workspace:    "synth-ws",
		SessionClass: string(entry.SessionDirectHuman),
	}
	if !reflect.DeepEqual(prov, wantProv) {
		t.Fatalf("shared provenance = %+v, want %+v", prov, wantProv)
	}
	day := KBDay{Day: "2026-06-01", Messages: []KBMessage{
		{N: 1, Text: "09:00 Alice: Synthetic line about the rollback rule"},
	}}
	in := BuildDailyInput(item, day, "dm", "en", prov)
	if in.Provenance != prov {
		t.Fatal("BuildDailyInput must attach the exact shared provenance pointer")
	}
	// The archive write point stores the identical value.
	row := RawEntry{Key: "archive-key", Chat: item.Chat, Day: item.Day, Step: "daily",
		Text: `{"observations":[]}`, Provenance: prov}
	if !reflect.DeepEqual(in.Provenance, row.Provenance) {
		t.Fatalf("input provenance %+v != archive row provenance %+v", in.Provenance, row.Provenance)
	}
	req, err := RenderContractRequest(item, in)
	if err != nil {
		t.Fatal(err)
	}
	var wire struct {
		Provenance *schema.Provenance `json:"provenance"`
	}
	if err := json.Unmarshal([]byte(req.UserJSON), &wire); err != nil {
		t.Fatalf("decode request user JSON: %v", err)
	}
	if !reflect.DeepEqual(wire.Provenance, wantProv) {
		t.Fatalf("request provenance = %+v, want %+v", wire.Provenance, wantProv)
	}
	for _, frag := range []string{`"provenance":{`, `"system":"S8"`, `"space":"synth-space"`,
		`"workspace":"synth-ws"`, `"session_class":"direct_human"`} {
		if !strings.Contains(req.UserJSON, frag) {
			t.Errorf("history request JSON missing %s: %s", frag, req.UserJSON)
		}
	}
}

// TestE2HistoryBuildDailyInputLegacyJSONWithoutProvenance pins the byte-identical
// legacy request shape when no provenance block is supplied (an old archive row
// or a source with no derivable block): the optional field is omitted and the
// JSON is exactly the pre-E2 BuildDailyInput output for the deterministic fixture.
func TestE2HistoryBuildDailyInputLegacyJSONWithoutProvenance(t *testing.T) {
	item := QueueItem{Chat: "synth-chat-001", Day: "2026-06-01"}
	day := KBDay{Day: "2026-06-01", Messages: []KBMessage{
		{N: 1, Text: "09:00 Alice: Synthetic line"},
	}}
	in := BuildDailyInput(item, day, "dm", "en", nil)
	if in.Provenance != nil {
		t.Fatalf("nil provenance must stay unset, got %+v", in.Provenance)
	}
	raw, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
		t.Fatal(err)
	}
	if _, ok := decoded["provenance"]; ok {
		t.Fatalf("legacy history input must omit provenance: %s", raw)
	}
	want := `{"day":"2026-06-01","chat":"synth-chat-001","chat_name":"synth-chat-001","kind":"dm","owner_names":null,"lines":[{"n":1,"time":"09:00","speaker":"Alice","text":"Synthetic line"}],"known_entities":null,"node_types":null,"predicates":null,"language":"en","graph":false,"user_word":"the user"}`
	if string(raw) != want {
		t.Fatalf("legacy BuildDailyInput JSON changed:\n got %s\nwant %s", raw, want)
	}
}
