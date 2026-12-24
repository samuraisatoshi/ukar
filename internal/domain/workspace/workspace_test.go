package workspace_test

import (
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

func TestNewWorkspace_Invariants(t *testing.T) {
	t.Run("valid", func(t *testing.T) {
		w, err := workspace.NewWorkspace("my-ws", "My Workspace", "/home/dev/project")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if w.ID.String() != "my-ws" {
			t.Errorf("expected id=my-ws, got %q", w.ID.String())
		}
		if w.Status != workspace.StatusActive {
			t.Errorf("expected status=active, got %q", w.Status)
		}
	})

	t.Run("empty id", func(t *testing.T) {
		_, err := workspace.NewWorkspace("", "Name", "/dir")
		if err == nil {
			t.Fatal("expected error for empty id")
		}
	})

	t.Run("id too long", func(t *testing.T) {
		long := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" // 66 chars
		_, err := workspace.NewWorkspace(long, "Name", "/dir")
		if err == nil {
			t.Fatal("expected error for id > 64 chars")
		}
	})

	t.Run("invalid id chars", func(t *testing.T) {
		_, err := workspace.NewWorkspace("my ws!", "Name", "/dir")
		if err == nil {
			t.Fatal("expected error for id with invalid chars")
		}
	})

	t.Run("empty name", func(t *testing.T) {
		_, err := workspace.NewWorkspace("valid-id", "", "/dir")
		if err == nil {
			t.Fatal("expected error for empty name")
		}
	})
}

func TestArchiveActivate_Transitions(t *testing.T) {
	w, _ := workspace.NewWorkspace("ws1", "Test", "/dir")

	if err := w.Archive(); err != nil {
		t.Fatalf("Archive: %v", err)
	}
	if w.Status != workspace.StatusArchived {
		t.Errorf("expected archived, got %q", w.Status)
	}

	// Double archive should error.
	if err := w.Archive(); err == nil {
		t.Fatal("expected error for double archive")
	}

	if err := w.Activate(); err != nil {
		t.Fatalf("Activate: %v", err)
	}
	if w.Status != workspace.StatusActive {
		t.Errorf("expected active, got %q", w.Status)
	}

	// Double activate should error.
	if err := w.Activate(); err == nil {
		t.Fatal("expected error for double activate")
	}
}

func TestUpsertCloudProject_Deduplication(t *testing.T) {
	w, _ := workspace.NewWorkspace("ws2", "Test", "/dir")

	e1 := workspace.CloudProjectEntry{ID: "proj-a", Provider: workspace.ProviderGCP, Env: "prod", IsDefault: false}
	if err := w.UpsertCloudProject(e1); err != nil {
		t.Fatalf("first upsert: %v", err)
	}
	if len(w.CloudProjects) != 1 {
		t.Fatalf("expected 1 project, got %d", len(w.CloudProjects))
	}

	// Upsert same (ID, Env) — should update, not append.
	e2 := workspace.CloudProjectEntry{ID: "proj-a", Provider: workspace.ProviderGCP, Env: "prod", IsDefault: true}
	if err := w.UpsertCloudProject(e2); err != nil {
		t.Fatalf("second upsert: %v", err)
	}
	if len(w.CloudProjects) != 1 {
		t.Fatalf("expected still 1 project, got %d", len(w.CloudProjects))
	}
	if !w.CloudProjects[0].IsDefault {
		t.Error("expected project to be default after second upsert")
	}

	// Add second project in same env — first should lose default.
	e3 := workspace.CloudProjectEntry{ID: "proj-b", Provider: workspace.ProviderGCP, Env: "prod", IsDefault: true}
	if err := w.UpsertCloudProject(e3); err != nil {
		t.Fatalf("third upsert: %v", err)
	}
	for _, p := range w.CloudProjects {
		if p.ID == "proj-a" && p.IsDefault {
			t.Error("proj-a should have been demoted from default")
		}
	}
}

func TestSetActiveEnv_Validation(t *testing.T) {
	w, _ := workspace.NewWorkspace("ws3", "Test", "/dir")

	// No cloud projects — should fail.
	if err := w.SetActiveEnv("prod"); err == nil {
		t.Fatal("expected error when no cloud projects exist")
	}

	if err := w.UpsertCloudProject(workspace.CloudProjectEntry{
		ID: "proj-x", Provider: workspace.ProviderAWS, Env: "staging",
	}); err != nil {
		t.Fatal(err)
	}

	// Wrong env — should fail.
	if err := w.SetActiveEnv("prod"); err == nil {
		t.Fatal("expected error for unknown env")
	}

	// Correct env — should succeed.
	if err := w.SetActiveEnv("staging"); err != nil {
		t.Fatalf("SetActiveEnv: %v", err)
	}
	if w.ActiveEnv != "staging" {
		t.Errorf("expected activeEnv=staging, got %q", w.ActiveEnv)
	}
}

func TestRemoveCloudProject_ClearsActiveEnv(t *testing.T) {
	w, _ := workspace.NewWorkspace("ws4", "Test", "/dir")

	_ = w.UpsertCloudProject(workspace.CloudProjectEntry{
		ID: "proj-z", Provider: workspace.ProviderAzure, Env: "dev",
	})
	_ = w.SetActiveEnv("dev")

	removed := w.RemoveCloudProject("proj-z", "dev")
	if !removed {
		t.Fatal("expected project to be removed")
	}
	if w.ActiveEnv != "" {
		t.Errorf("expected activeEnv to be cleared, got %q", w.ActiveEnv)
	}
}

func TestAddExternalPath_ValidationAndDedup(t *testing.T) {
	w, _ := workspace.NewWorkspace("ws5", "Test", "/dir")

	if err := w.AddExternalPath("", "no reason"); err == nil {
		t.Fatal("expected error for empty path")
	}
	if err := w.AddExternalPath("relative/path", "no reason"); err == nil {
		t.Fatal("expected error for non-absolute path")
	}

	if err := w.AddExternalPath("/tmp/ukar-logs", "bash output logs"); err != nil {
		t.Fatalf("AddExternalPath: %v", err)
	}
	if len(w.ExternalPaths) != 1 {
		t.Fatalf("expected 1 external path, got %d", len(w.ExternalPaths))
	}

	// Re-adding the same path updates in place instead of duplicating.
	if err := w.AddExternalPath("/tmp/ukar-logs", "updated reason"); err != nil {
		t.Fatalf("AddExternalPath (update): %v", err)
	}
	if len(w.ExternalPaths) != 1 {
		t.Fatalf("expected still 1 external path after re-add, got %d", len(w.ExternalPaths))
	}
	if w.ExternalPaths[0].Reason != "updated reason" {
		t.Errorf("expected reason to be updated, got %q", w.ExternalPaths[0].Reason)
	}
}

func TestRemoveExternalPath(t *testing.T) {
	w, _ := workspace.NewWorkspace("ws6", "Test", "/dir")
	_ = w.AddExternalPath("/tmp/ukar-logs", "bash output logs")

	if removed := w.RemoveExternalPath("/tmp/does-not-exist"); removed {
		t.Error("expected false removing an unregistered path")
	}
	if removed := w.RemoveExternalPath("/tmp/ukar-logs"); !removed {
		t.Fatal("expected true removing a registered path")
	}
	if len(w.ExternalPaths) != 0 {
		t.Errorf("expected 0 external paths after removal, got %d", len(w.ExternalPaths))
	}
}
