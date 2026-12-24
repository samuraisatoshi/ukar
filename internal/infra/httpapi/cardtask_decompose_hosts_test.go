// CD-TOOLNAME-HOST-FORMATS: the decompose answer carries each contract's allowed
// tools spelled for Claude Code and for OpenCode, derived from the stored list.
package httpapi_test

import (
	"encoding/json"
	"net/http"
	"reflect"
	"testing"
)

func TestCardTaskDecompose_ContractCarriesAllowedToolsForBothHosts(t *testing.T) {
	srv := newDecomposeServer(t)
	defer srv.Close()

	resp := postDecompose(t, srv, "CD-IRE-033", "WS-B")
	defer resp.Body.Close()
	body := readBodyStr(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d; body=%q", resp.StatusCode, body)
	}

	var tasks []struct {
		Contract struct {
			AllowedTools       []string `json:"allowed_tools"`
			AllowedToolsByHost struct {
				ClaudeCode []string `json:"claude_code"`
				OpenCode   []string `json:"opencode"`
			} `json:"allowed_tools_by_host"`
		} `json:"contract"`
	}
	if err := json.Unmarshal([]byte(body), &tasks); err != nil || len(tasks) == 0 {
		t.Fatalf("decompose answer is not a list of tasks: %v; body=%q", err, body)
	}
	c := tasks[0].Contract
	wantOpenCode := []string{
		"ukar-code_file_read", "ukar-code_file_edit-lines", "ukar-system_system_bash", "ukar-code_lsp_workspace-symbols",
	}
	if !reflect.DeepEqual(c.AllowedToolsByHost.OpenCode, wantOpenCode) {
		t.Errorf("opencode list = %v, want %v", c.AllowedToolsByHost.OpenCode, wantOpenCode)
	}
	if !reflect.DeepEqual(c.AllowedToolsByHost.ClaudeCode, c.AllowedTools) {
		t.Errorf("claude_code list %v must equal the stored allowed_tools %v", c.AllowedToolsByHost.ClaudeCode, c.AllowedTools)
	}
}
