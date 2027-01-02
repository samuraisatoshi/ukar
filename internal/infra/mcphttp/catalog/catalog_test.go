package catalog_test

import (
	"encoding/json"
	"math"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/infra/mcphttp/catalog"
)

func TestLoadAllProfilesAndOverrides(t *testing.T) {
	cat, err := catalog.Load()
	if err != nil {
		t.Fatalf("Load() failed: %v", err)
	}
	wantProfiles := []string{"all", "code", "core", "data", "infra", "kanban", "security", "system", "workspace"}
	gotProfiles := cat.ProfileNames()
	if len(gotProfiles) != len(wantProfiles) {
		t.Fatalf("profiles = %v, want %v", gotProfiles, wantProfiles)
	}
	for i := range wantProfiles {
		if gotProfiles[i] != wantProfiles[i] {
			t.Fatalf("profile[%d] = %q, want %q", i, gotProfiles[i], wantProfiles[i])
		}
	}

	coreTools, ok := cat.ProfileTools("core")
	if !ok || len(coreTools) != 27 {
		t.Fatalf("core tool count = %d (ok=%v), want 27", len(coreTools), ok)
	}
	coreFileRead, ok := cat.LookupTool("core", "file.read")
	if !ok || coreFileRead.Dispatch.Kind != catalog.DispatchUnwrapArgs {
		t.Fatalf("core file.read dispatch = %+v (ok=%v), want unwrap_args", coreFileRead.Dispatch, ok)
	}
	codeFileRead, ok := cat.LookupTool("code", "file.read")
	if !ok || codeFileRead.Dispatch.Kind != catalog.DispatchPost {
		t.Fatalf("code file.read dispatch = %+v (ok=%v), want post", codeFileRead.Dispatch, ok)
	}

	for _, name := range []string{
		"config.get",
		"workspace.resolve-path",
		"ref.read",
		"doc.summarize",
		"security.surface-check",
		"azure-pipeline-trigger",
	} {
		if !containsTool(cat, "all", name) {
			t.Fatalf("all profile missing restored tool %q", name)
		}
	}

	for _, p := range wantProfiles {
		tools, ok := cat.ProfileTools(p)
		if !ok {
			t.Fatalf("ProfileTools(%q) returned !ok", p)
		}
		for _, td := range tools {
			var obj map[string]any
			if err := json.Unmarshal(td.InputSchema, &obj); err != nil {
				t.Fatalf("%s:%s invalid JSON schema: %v", p, td.Name, err)
			}
			if obj["type"] != "object" {
				t.Fatalf("%s:%s schema type = %v, want object", p, td.Name, obj["type"])
			}
		}
	}
}

func TestResourcesTemplatesPromptsAndBudget(t *testing.T) {
	cat, err := catalog.Load()
	if err != nil {
		t.Fatalf("Load() failed: %v", err)
	}
	if tokens := int(math.Ceil(float64(len(cat.Instructions)) / 4.0)); tokens > 150 {
		t.Fatalf("instructions budget exceeded: %d tokens > 150", tokens)
	}
	if len(cat.StaticResources) != 6 {
		t.Fatalf("static_resources = %d, want 6", len(cat.StaticResources))
	}
	var foundWorkerContract, foundMode bool
	for _, r := range cat.StaticResources {
		if r.Text == "" || r.URI == "" {
			t.Fatalf("empty static resource: %+v", r)
		}
		if r.URI == "ukar://worker-contract" {
			foundWorkerContract = true
		}
		if r.URI == "ukar://ukar-mode" {
			foundMode = true
		}
	}
	if !foundWorkerContract {
		t.Fatal("missing static resource ukar://worker-contract")
	}
	if !foundMode {
		t.Fatal("missing static resource ukar://ukar-mode")
	}
	if len(cat.Playbooks) == 0 || len(cat.Principles) == 0 {
		t.Fatalf("expected non-empty playbooks (%d) and principles (%d)", len(cat.Playbooks), len(cat.Principles))
	}
	if len(cat.ResourceTemplates) < 2 {
		t.Fatalf("resource_templates = %d, want >= 2", len(cat.ResourceTemplates))
	}
	if len(cat.Prompts) != 10 {
		t.Fatalf("prompts = %d, want 10", len(cat.Prompts))
	}
}

func TestBuildHTTPRequestAdapters(t *testing.T) {
	cat, err := catalog.Load()
	if err != nil {
		t.Fatalf("Load() failed: %v", err)
	}

	t.Run("agent.list priority GET", func(t *testing.T) {
		td, _ := cat.LookupTool("code", "agent.list")
		plan, err := catalog.BuildHTTPRequest(td.Dispatch, json.RawMessage(`{"status":"active","role":"reviewer"}`))
		if err != nil {
			t.Fatal(err)
		}
		if plan.Method != http.MethodGet || plan.Query.Get("status") != "active" || plan.Query.Get("role") != "" {
			t.Fatalf("unexpected plan: %+v", plan)
		}
	})

	t.Run("agent.health header extraction", func(t *testing.T) {
		td, _ := cat.LookupTool("code", "agent.health")
		plan, err := catalog.BuildHTTPRequest(td.Dispatch, json.RawMessage(`{"instance_id":"i-1","load":42,"registration_token":"tok"}`))
		if err != nil {
			t.Fatal(err)
		}
		if plan.ExtraHeaders["X-Agent-Instance-ID"] != "i-1" {
			t.Fatalf("headers = %+v", plan.ExtraHeaders)
		}
		body := decodeMap(t, plan.Body)
		if _, exists := body["instance_id"]; exists || body["load"] != float64(42) {
			t.Fatalf("body = %+v", body)
		}
	})

	t.Run("workspace.get-context rename", func(t *testing.T) {
		td, _ := cat.LookupTool("workspace", "workspace.get-context")
		plan, err := catalog.BuildHTTPRequest(td.Dispatch, json.RawMessage(`{"workspace_id":"ukar"}`))
		if err != nil {
			t.Fatal(err)
		}
		body := decodeMap(t, plan.Body)
		if body["id"] != "ukar" {
			t.Fatalf("body = %+v", body)
		}
		if _, exists := body["workspace_id"]; exists {
			t.Fatalf("workspace_id should be renamed to id: %+v", body)
		}
	})

	t.Run("kanban.manage action dispatch and unknown action", func(t *testing.T) {
		td, _ := cat.LookupTool("core", "kanban.manage")
		plan, err := catalog.BuildHTTPRequest(td.Dispatch, json.RawMessage(`{"workspace_id":"ukar","action":"card-get","payload":{"id":"CD-1"}}`))
		if err != nil {
			t.Fatal(err)
		}
		if plan.Endpoint != "kanban.card-get" {
			t.Fatalf("endpoint = %q, want kanban.card-get", plan.Endpoint)
		}
		body := decodeMap(t, plan.Body)
		if body["id"] != "CD-1" || body["workspace_id"] != "ukar" {
			t.Fatalf("body = %+v", body)
		}
		if _, err := catalog.BuildHTTPRequest(td.Dispatch, json.RawMessage(`{"action":"invalid"}`)); err == nil {
			t.Fatal("expected error for unknown action")
		}
	})

	t.Run("core file.read unwrap args", func(t *testing.T) {
		td, _ := cat.LookupTool("core", "file.read")
		plan, err := catalog.BuildHTTPRequest(td.Dispatch, json.RawMessage(`{"workspace_id":"ukar","args":{"path":"README.md"}}`))
		if err != nil {
			t.Fatal(err)
		}
		body := decodeMap(t, plan.Body)
		if body["path"] != "README.md" || body["workspace_id"] != "ukar" {
			t.Fatalf("body = %+v", body)
		}
	})

	t.Run("ref.read defaults", func(t *testing.T) {
		td, _ := cat.LookupTool("code", "ref.read")
		plan, err := catalog.BuildHTTPRequest(td.Dispatch, json.RawMessage(`{"ref":"ref:art:123"}`))
		if err != nil {
			t.Fatal(err)
		}
		body := decodeMap(t, plan.Body)
		if body["offset"] != float64(0) || body["limit"] != float64(120) {
			t.Fatalf("body = %+v", body)
		}
	})

	t.Run("memory.audit allowlist", func(t *testing.T) {
		td, _ := cat.LookupTool("workspace", "memory.audit")
		plan, err := catalog.BuildHTTPRequest(td.Dispatch, json.RawMessage(`{"verify":true,"evil":"/etc/passwd"}`))
		if err != nil {
			t.Fatal(err)
		}
		body := decodeMap(t, plan.Body)
		if _, exists := body["evil"]; exists || body["verify"] != true {
			t.Fatalf("body = %+v", body)
		}
	})

	t.Run("doc.summarize blank need omitted", func(t *testing.T) {
		td, _ := cat.LookupTool("code", "doc.summarize")
		plan, err := catalog.BuildHTTPRequest(td.Dispatch, json.RawMessage(`{"target":"README.md","type":"overview","need":"   "}`))
		if err != nil {
			t.Fatal(err)
		}
		body := decodeMap(t, plan.Body)
		if _, exists := body["need"]; exists {
			t.Fatalf("blank need should be omitted: %+v", body)
		}
	})

	t.Run("endpoint rename task.submit", func(t *testing.T) {
		td, _ := cat.LookupTool("code", "task.submit")
		plan, err := catalog.BuildHTTPRequest(td.Dispatch, json.RawMessage(`{"agent_id":"a","prompt":"hi"}`))
		if err != nil {
			t.Fatal(err)
		}
		if plan.Endpoint != "a2a.task.send" {
			t.Fatalf("endpoint = %q, want a2a.task.send", plan.Endpoint)
		}
	})
}

func TestUnderscoreToolStyleCollisionFree(t *testing.T) {
	cat, err := catalog.Load()
	if err != nil {
		t.Fatalf("Load() failed: %v", err)
	}
	validRe := regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)
	for _, profile := range cat.ProfileNames() {
		seen := make(map[string]string)
		for _, canonical := range cat.Profiles[profile] {
			alias := catalog.FormatToolName(canonical, catalog.ToolStyleUnderscore)
			if strings.Contains(alias, ".") || !validRe.MatchString(alias) {
				t.Fatalf("%s:%s invalid underscore alias %q", profile, canonical, alias)
			}
			if prev, dup := seen[alias]; dup && prev != canonical {
				t.Fatalf("profile %s collision: %q and %q -> %q", profile, prev, canonical, alias)
			}
			seen[alias] = canonical
			resolved, ok := cat.ResolveTool(profile, alias, catalog.ToolStyleUnderscore)
			if !ok || resolved.Name != canonical {
				t.Fatalf("ResolveTool(%s, %s, underscore) = (%q, %v), want %q", profile, alias, resolved.Name, ok, canonical)
			}
		}
	}
	// Verify qa.ask (core override) and qa_ask (workspace) both resolve cleanly inside their own profiles.
	if td, ok := cat.ResolveTool("core", "qa_ask", catalog.ToolStyleUnderscore); !ok || td.Name != "qa.ask" {
		t.Fatalf("core qa_ask = (%q, %v), want qa.ask", td.Name, ok)
	}
	if td, ok := cat.ResolveTool("workspace", "qa_ask", catalog.ToolStyleUnderscore); !ok || td.Name != "qa_ask" {
		t.Fatalf("workspace qa_ask = (%q, %v), want qa_ask", td.Name, ok)
	}
}

func containsTool(cat *catalog.Catalog, profile, want string) bool {
	for _, name := range cat.Profiles[profile] {
		if name == want {
			return true
		}
	}
	return false
}

func decodeMap(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("unmarshal body: %v", err)
	}
	return m
}
