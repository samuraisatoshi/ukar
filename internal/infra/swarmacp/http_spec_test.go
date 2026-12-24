package swarmacp

import (
	"encoding/json"
	"testing"

	swarmapp "github.com/samuraisatoshi/ukar/internal/app/swarm"
)

func TestScopedServers_HTTPAndStdio(t *testing.T) {
	ws := NewWorkerSessions(WorkerSessionsConfig{
		CoreURL:     "http://127.0.0.1:6583",
		WorkspaceID: "ukar",
		MCPServers: []MCPServerSpec{
			{
				Name:    "ukar-stream",
				URL:     "http://127.0.0.1:6583/mcp/v1/stream",
				Headers: map[string]string{"Authorization": "Bearer bot-tok"},
			},
			{
				Name:    "ukar-stdio",
				Command: "node",
				Args:    []string{"mcp/ukar-code.js"},
			},
		},
	})
	specs := ws.scopedServers(swarmapp.SessionTag{RunID: "r1", WorkerID: "w1"}, nil)
	if len(specs) != 2 {
		t.Fatalf("len(specs) = %d, want 2", len(specs))
	}
	httpSpec := specs[0]
	if httpSpec.Type != "http" || httpSpec.URL != "http://127.0.0.1:6583/mcp/v1/stream" {
		t.Fatalf("unexpected HTTP spec: %+v", httpSpec)
	}
	if httpSpec.Headers["Authorization"] != "Bearer bot-tok" ||
		httpSpec.Headers["X-Ukar-Worker-ID"] != "w1" ||
		httpSpec.Headers["X-Ukar-Run-ID"] != "r1" ||
		httpSpec.Headers["X-Ukar-Workspace"] != "ukar" {
		t.Fatalf("unexpected HTTP headers: %+v", httpSpec.Headers)
	}
	raw, err := json.Marshal(httpSpec)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if _, hasCmd := decoded["command"]; hasCmd {
		t.Fatalf("HTTP spec should omit command: %s", raw)
	}
	if specs[1].Command != "node" || specs[1].Env["X-Ukar-Worker-ID"] != "w1" {
		t.Fatalf("stdio spec regressed: %+v", specs[1])
	}
}
