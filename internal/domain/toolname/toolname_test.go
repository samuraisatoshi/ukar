package toolname_test

import (
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/toolname"
)

// vectors.json is shared with scripts/lib/ukar-tool-ref.test.js so the Go core and
// the JS hooks cannot spell a tool differently.
type vectors struct {
	Valid []struct {
		Claude   string `json:"claude"`
		OpenCode string `json:"opencode"`
		Server   string `json:"server"`
		Tool     string `json:"tool"`
	} `json:"valid"`
	Invalid []string `json:"invalid"`
}

func loadVectors(t *testing.T) vectors {
	t.Helper()
	raw, err := os.ReadFile("testdata/vectors.json")
	if err != nil {
		t.Fatalf("read vectors: %v", err)
	}
	var v vectors
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatalf("decode vectors: %v", err)
	}
	if len(v.Valid) == 0 || len(v.Invalid) == 0 {
		t.Fatalf("vectors file is empty: %+v", v)
	}
	return v
}

func TestParse_BothSpellings_SameRef_AndSpellBackBothWays(t *testing.T) {
	for _, c := range loadVectors(t).Valid {
		fromClaude, err := toolname.Parse(c.Claude)
		if err != nil {
			t.Fatalf("parse %q: %v", c.Claude, err)
		}
		fromOpenCode, err := toolname.Parse(c.OpenCode)
		if err != nil {
			t.Fatalf("parse %q: %v", c.OpenCode, err)
		}
		if fromClaude != fromOpenCode {
			t.Errorf("%q and %q must be the same tool: %+v vs %+v", c.Claude, c.OpenCode, fromClaude, fromOpenCode)
		}
		if fromClaude.Server() != c.Server || fromClaude.Tool() != c.Tool {
			t.Errorf("%q: server/tool = %q/%q, want %q/%q", c.Claude, fromClaude.Server(), fromClaude.Tool(), c.Server, c.Tool)
		}
		if got, _ := fromOpenCode.Spell(toolname.ClaudeCode); got != c.Claude {
			t.Errorf("opencode %q -> claude = %q, want %q", c.OpenCode, got, c.Claude)
		}
		if got, _ := fromClaude.Spell(toolname.OpenCode); got != c.OpenCode {
			t.Errorf("claude %q -> opencode = %q, want %q", c.Claude, got, c.OpenCode)
		}
	}
}

func TestParse_RefusesWhatItDoesNotRecognise(t *testing.T) {
	for _, name := range loadVectors(t).Invalid {
		if ref, err := toolname.Parse(name); !errors.Is(err, toolname.ErrInvalid) {
			t.Errorf("Parse(%q) = %+v, %v; want ErrInvalid", name, ref, err)
		}
	}
}

func TestSpell_ZeroRefAndUnknownHost_Refused(t *testing.T) {
	if _, err := (toolname.Ref{}).Spell(toolname.OpenCode); !errors.Is(err, toolname.ErrInvalid) {
		t.Errorf("zero ref: want ErrInvalid, got %v", err)
	}
	ref, err := toolname.New("ukar-code", "file_read")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ref.Spell(toolname.Host("vscode")); err == nil {
		t.Error("unknown host must be refused, not guessed")
	}
}

func TestSpellAll_KeepsOrder_AndReportsTheUnrecognised(t *testing.T) {
	got := toolname.SpellAll([]string{
		"mcp__ukar-code__file_read", "Bash", "ukar-system_system_bash", "mcp__ukar_code__x",
	})
	want := toolname.HostSpellings{
		ClaudeCode:   []string{"mcp__ukar-code__file_read", "mcp__ukar-system__system_bash"},
		OpenCode:     []string{"ukar-code_file_read", "ukar-system_system_bash"},
		Unrecognised: []string{"Bash", "mcp__ukar_code__x"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("SpellAll = %+v, want %+v", got, want)
	}
	if empty := toolname.SpellAll(nil); empty.ClaudeCode == nil || empty.OpenCode == nil {
		t.Errorf("lists must encode as [] not null, got %+v", empty)
	}
}
