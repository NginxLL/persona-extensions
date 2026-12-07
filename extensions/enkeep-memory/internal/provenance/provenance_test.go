package provenance

import (
	"testing"

	"github.com/nwverse/persona-extensions/extensions/enkeep-memory/internal/entry"
)

func TestSystemCodeStrict(t *testing.T) {
	cases := []struct {
		ref  string
		kind string
		want string
	}{
		{"chats/persona-synth-1", "", entry.SrcAssistant},
		{"persona-synth-1", "", entry.SrcAssistant}, // bare persona chat id normalizes under chats
		{"chats/persona-", "", entry.SrcAssistant},
		{"agents/synth-agent-1", "", entry.SrcAgent},
		{"segments/synth-seg-1", "", entry.SrcTools},
		{"chats/synth-seg", "segments", entry.SrcTools},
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
		{"external/synth-x", "", ""}, // slashed unknown prefix: strict empty
		{"wechat/123", "", ""},       // unknown connector prefix
		{"external/x", "dm", ""},     // kind does not rescue an unknown prefix
	}
	for _, tc := range cases {
		if got := SystemCodeStrict(tc.ref, tc.kind); got != tc.want {
			t.Errorf("SystemCodeStrict(%q,%q) = %q, want %q", tc.ref, tc.kind, got, tc.want)
		}
	}
}

func TestSplitRef(t *testing.T) {
	if k, id := SplitRef("chats/eng-1"); k != "chats" || id != "eng-1" {
		t.Fatalf("split prefixed = %q,%q", k, id)
	}
	if k, id := SplitRef("eng-1"); k != "chats" || id != "eng-1" {
		t.Fatalf("split bare = %q,%q", k, id)
	}
	if k, id := SplitRef("agents/a1"); k != "agents" || id != "a1" {
		t.Fatalf("split agents = %q,%q", k, id)
	}
}

func TestSessionClass(t *testing.T) {
	cases := []struct {
		name string
		ref  string
		kind string
		tags []string
		want entry.SessionClass
	}{
		{"valid tag wins", "chats/x", "", []string{"session_class:dispatched_task"}, entry.SessionDispatchedTask},
		{"uppercase tag normalized", "chats/x", "", []string{"session_class:DIRECT_HUMAN"}, entry.SessionDirectHuman},
		{"invalid tag ignored then ref default", "chats/persona-x", "", []string{"session_class:bogus"}, entry.SessionDirectHuman},
		{"scheduled tag wins over S1 default", "chats/persona-x", "", []string{"session_class:scheduled"}, entry.SessionScheduled},
		{"untagged S1 is direct human", "chats/persona-x", "", nil, entry.SessionDirectHuman},
		{"segments prefix is coding agent", "segments/x", "", nil, entry.SessionCodingAgent},
		{"segments kind", "chats/x", "segments", nil, entry.SessionCodingAgent},
		{"by_persona tag is dispatched", "agents/x", "", []string{"by_persona"}, entry.SessionDispatchedTask},
		{"plain chat without tags has no class", "chats/synth-dm", "dm", nil, ""},
		{"unknown agent without class tag is empty", "agents/synth-a", "agent", nil, ""},
		{"empty ref is empty", "", "", nil, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := SessionClass(tc.ref, tc.kind, tc.tags); got != tc.want {
				t.Fatalf("SessionClass = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestDeriveOmitsEmptyBlock(t *testing.T) {
	if p := Derive(Input{}); p != nil {
		t.Fatalf("all-empty input must yield nil block, got %+v", p)
	}
	// Unknown provenance with no metadata -> nil (no guessed S8, no {}).
	if p := Derive(Input{Ref: "external/x"}); p != nil {
		t.Fatalf("unknown ref must yield nil, got %+v", p)
	}
	p := Derive(Input{
		Ref:       "chats/persona-x",
		Space:     "  synth-space  ",
		Workspace: " synth-ws ",
		Tags:      []string{"workspace:synth-ws", "session_class:direct_human"},
	})
	if p == nil {
		t.Fatal("expected block")
	}
	if p.System != entry.SrcAssistant || p.Space != "synth-space" ||
		p.Workspace != "synth-ws" || p.SessionClass != string(entry.SessionDirectHuman) {
		t.Fatalf("derived block wrong: %+v", p)
	}
	// A pre-derived rich class is normalized/kept.
	p2 := Derive(Input{Ref: "chats/x", SessionClass: "coding_agent"})
	if p2 == nil || p2.SessionClass != string(entry.SessionCodingAgent) {
		t.Fatalf("pre-derived session class not kept: %+v", p2)
	}
}
