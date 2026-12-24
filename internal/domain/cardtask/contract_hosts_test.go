package cardtask

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// CD-TOOLNAME-HOST-FORMATS: every contract answer carries the allowed tools
// spelled for Claude Code and for OpenCode, derived from the stored list.

func contractWithTools(t *testing.T, tools []string) TaskContract {
	t.Helper()
	taskID, cardID, summary, unit, ac := validContractArgs()
	c, err := NewTaskContract(taskID, cardID, summary, unit, nil, nil, nil, ac, nil, tools, nil)
	if err != nil {
		t.Fatalf("build contract: %v", err)
	}
	return c
}

func encodeContract(t *testing.T, v any) map[string]json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("unmarshal %s: %v", raw, err)
	}
	return m
}

func TestContractJSON_AllowedToolsByHost_DerivedFromTheStoredList(t *testing.T) {
	c := contractWithTools(t, []string{"mcp__ukar-code__file_read", "mcp__ukar-system__system_bash", "Bash"})
	m := encodeContract(t, c)

	var stored []string
	if err := json.Unmarshal(m["allowed_tools"], &stored); err != nil || !reflect.DeepEqual(stored, c.AllowedTools) {
		t.Fatalf("stored list must stay as written (Claude Code spelling), got %s (%v)", m["allowed_tools"], err)
	}
	var byHost struct {
		ClaudeCode   []string `json:"claude_code"`
		OpenCode     []string `json:"opencode"`
		Unrecognised []string `json:"unrecognised"`
	}
	if err := json.Unmarshal(m["allowed_tools_by_host"], &byHost); err != nil {
		t.Fatalf("allowed_tools_by_host missing or malformed in %v: %v", m, err)
	}
	wantClaude := []string{"mcp__ukar-code__file_read", "mcp__ukar-system__system_bash"}
	wantOpenCode := []string{"ukar-code_file_read", "ukar-system_system_bash"}
	if !reflect.DeepEqual(byHost.ClaudeCode, wantClaude) || !reflect.DeepEqual(byHost.OpenCode, wantOpenCode) {
		t.Errorf("by host = %+v, want claude %v opencode %v", byHost, wantClaude, wantOpenCode)
	}
	if !reflect.DeepEqual(byHost.Unrecognised, []string{"Bash"}) {
		t.Errorf("a name that is not an MCP tool must be reported, not guessed: %v", byHost.Unrecognised)
	}
}

func TestContractJSON_NoAllowedTools_NoHostList_AndOtherFieldsUntouched(t *testing.T) {
	m := encodeContract(t, contractWithTools(t, nil))
	if _, has := m["allowed_tools_by_host"]; has {
		t.Errorf("no allowed tools: the derived list must be omitted, got %s", m["allowed_tools_by_host"])
	}
	for _, key := range []string{"task_id", "card_id", "card_summary", "unit", "acceptance_criteria"} {
		if _, ok := m[key]; !ok {
			t.Errorf("field %q lost by the custom marshaller: %v", key, m)
		}
	}
}

func TestContractJSON_InsideACardTask_AndThroughAPointer(t *testing.T) {
	c := contractWithTools(t, []string{"mcp__ukar-code__file_read"})
	for name, v := range map[string]any{"value": c, "pointer": &c, "nested": struct {
		Contract TaskContract `json:"contract"`
	}{c}} {
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !json.Valid(raw) || !strings.Contains(string(raw), `"allowed_tools_by_host"`) {
			t.Errorf("%s: allowed_tools_by_host missing in %s", name, raw)
		}
	}
}
