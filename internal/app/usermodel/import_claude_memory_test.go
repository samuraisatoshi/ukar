package usermodel

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/usermodel"
)

// writeMemoryFile creates dir/name.md with the given frontmatter+body under
// the Claude Code local-memory layout ClaudeMemoryDir expects.
func writeMemoryFile(t *testing.T, dir, name, obsType, description, body string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	content := "---\nname: " + name + "\ndescription: \"" + description + "\"\nmetadata:\n  type: " + obsType + "\n---\n\n" + body + "\n"
	path := filepath.Join(dir, name+".md")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	return path
}

func TestImportClaudeMemory_ImportsOneObservationPerFile(t *testing.T) {
	claudeHome := t.TempDir()
	projectDir := "/Users/me/repo"
	memDir := ClaudeMemoryDir(claudeHome, projectDir)

	writeMemoryFile(t, memDir, "feedback-verbosity", "feedback", "dense output", "Output deve ser denso.")
	writeMemoryFile(t, memDir, "ukar-git-branch-model", "project", "branch model", "dev/feature->dev sem PR.")
	writeMemoryFile(t, memDir, "some-user-pref", "user", "user pref", "User prefers 4-space tabs.")

	store := newFakeStore()
	svc := newTestService(store, &fakeInference{})

	result, err := svc.ImportClaudeMemory(context.Background(), "ws-1", claudeHome, projectDir)
	if err != nil {
		t.Fatalf("ImportClaudeMemory: %v", err)
	}
	if len(result.Imported) != 3 || len(result.Skipped) != 0 {
		t.Fatalf("expected 3 imported, 0 skipped, got %+v", result)
	}

	// project/feedback types attach to the caller's workspace...
	wsActive, err := store.ListActive(context.Background(), "ws-1", "feedback-verbosity")
	if err != nil {
		t.Fatalf("ListActive(feedback-verbosity): %v", err)
	}
	if len(wsActive) != 1 || wsActive[0].Type != usermodel.ObservationCorrection {
		t.Fatalf("expected 1 correction-typed observation for feedback-verbosity in ws-1, got %+v", wsActive)
	}
	projActive, err := store.ListActive(context.Background(), "ws-1", "ukar-git-branch-model")
	if err != nil {
		t.Fatalf("ListActive(ukar-git-branch-model): %v", err)
	}
	if len(projActive) != 1 || projActive[0].Type != usermodel.ObservationConfirmation {
		t.Fatalf("expected 1 confirmation-typed observation for ukar-git-branch-model in ws-1, got %+v", projActive)
	}

	// ...but "user" type is forced global (workspace_id="") regardless of
	// the caller's workspace.
	globalActive, err := store.ListActive(context.Background(), "", "some-user-pref")
	if err != nil {
		t.Fatalf("ListActive(global, some-user-pref): %v", err)
	}
	if len(globalActive) != 1 || globalActive[0].Type != usermodel.ObservationPreference {
		t.Fatalf("expected 1 preference-typed observation for some-user-pref in the global partition, got %+v", globalActive)
	}
	wsUserActive, err := store.ListActive(context.Background(), "ws-1", "some-user-pref")
	if err != nil {
		t.Fatalf("ListActive(ws-1, some-user-pref): %v", err)
	}
	if len(wsUserActive) != 0 {
		t.Fatalf("a \"user\" type observation must never land in a specific workspace partition, got %+v", wsUserActive)
	}

	for _, o := range append(append([]usermodel.Observation{}, wsActive...), projActive...) {
		if o.Confidence != 1.0 {
			t.Fatalf("imported observations must have Confidence=1.0 (human-curated), got %+v", o)
		}
		if o.HostID != claudeMemoryHostID {
			t.Fatalf("imported observations must have HostID=%q, got %q", claudeMemoryHostID, o.HostID)
		}
	}
}

func TestImportClaudeMemory_ReimportIsIdempotent(t *testing.T) {
	claudeHome := t.TempDir()
	projectDir := "/Users/me/repo"
	memDir := ClaudeMemoryDir(claudeHome, projectDir)
	writeMemoryFile(t, memDir, "feedback-verbosity", "feedback", "dense output", "Output deve ser denso.")

	store := newFakeStore()
	svc := newTestService(store, &fakeInference{})

	first, err := svc.ImportClaudeMemory(context.Background(), "ws-1", claudeHome, projectDir)
	if err != nil {
		t.Fatalf("ImportClaudeMemory (1st): %v", err)
	}
	if len(first.Imported) != 1 {
		t.Fatalf("expected 1 imported on first run, got %+v", first)
	}

	second, err := svc.ImportClaudeMemory(context.Background(), "ws-1", claudeHome, projectDir)
	if err != nil {
		t.Fatalf("ImportClaudeMemory (2nd): %v", err)
	}
	if len(second.Imported) != 0 {
		t.Fatalf("re-importing an unchanged directory must import nothing new, got %+v", second)
	}
	if len(second.Skipped) != 1 || second.Skipped[0].Reason != "already imported" {
		t.Fatalf("expected 1 skip reason \"already imported\", got %+v", second.Skipped)
	}

	active, err := store.ListActive(context.Background(), "ws-1", "feedback-verbosity")
	if err != nil {
		t.Fatalf("ListActive: %v", err)
	}
	if len(active) != 1 {
		t.Fatalf("re-importing must not duplicate the Observation, got %d rows: %+v", len(active), active)
	}
}

func TestImportClaudeMemory_SkipsUnknownMetadataType(t *testing.T) {
	claudeHome := t.TempDir()
	projectDir := "/Users/me/repo"
	memDir := ClaudeMemoryDir(claudeHome, projectDir)
	writeMemoryFile(t, memDir, "mystery-note", "unknown-type", "desc", "body")

	store := newFakeStore()
	svc := newTestService(store, &fakeInference{})

	result, err := svc.ImportClaudeMemory(context.Background(), "ws-1", claudeHome, projectDir)
	if err != nil {
		t.Fatalf("ImportClaudeMemory: %v", err)
	}
	if len(result.Imported) != 0 || len(result.Skipped) != 1 {
		t.Fatalf("expected the unknown-type file to be skipped, not imported: %+v", result)
	}
}

func TestImportClaudeMemory_MissingDirIsError(t *testing.T) {
	store := newFakeStore()
	svc := newTestService(store, &fakeInference{})

	_, err := svc.ImportClaudeMemory(context.Background(), "ws-1", t.TempDir(), "/no/such/project")
	if err == nil {
		t.Fatal("expected an error when the memory directory does not exist")
	}
}

func TestUserModelService_ListAndHistory(t *testing.T) {
	store := newFakeStore()
	svc := newTestService(store, &fakeInference{response: `{"winner_index": 1, "confidence": 0.9}`})
	ctx := context.Background()

	loser, err := svc.Observe(ctx, "claude-code", "ws-1", "editor.tabsize", usermodel.ObservationPreference, "2-space", "e1", 0.3)
	if err != nil {
		t.Fatalf("Observe: %v", err)
	}
	winner, err := svc.Observe(ctx, "claude-code", "ws-1", "editor.tabsize", usermodel.ObservationCorrection, "4-space", "e2", 0.9)
	if err != nil {
		t.Fatalf("Observe: %v", err)
	}

	if _, err := svc.Reconcile(ctx, "ws-1", "editor.tabsize"); err != nil {
		t.Fatalf("Reconcile: %v", err)
	}

	list, err := svc.List(ctx, "ws-1", "editor.tabsize")
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) != 1 || list[0].ID != winner.ID {
		t.Fatalf("List must return only the active winner, got %+v", list)
	}

	history, err := svc.History(ctx, "ws-1", "editor.tabsize")
	if err != nil {
		t.Fatalf("History: %v", err)
	}
	if len(history) != 2 {
		t.Fatalf("History must return every observation including superseded ones, got %+v", history)
	}
	if history[0].ID != loser.ID || !history[0].Superseded {
		t.Fatalf("expected the loser first (oldest) and marked superseded, got %+v", history[0])
	}

	if _, err := svc.List(ctx, "ws-1", ""); err != usermodel.ErrTopicRequired {
		t.Fatalf("List with empty topic must return ErrTopicRequired, got %v", err)
	}
	if _, err := svc.History(ctx, "ws-1", ""); err != usermodel.ErrTopicRequired {
		t.Fatalf("History with empty topic must return ErrTopicRequired, got %v", err)
	}
}
