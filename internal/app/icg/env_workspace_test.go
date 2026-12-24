package icgapp_test

import (
	"strings"
	"testing"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
)

func TestService_LinkEnvWorkspace_RoundTrip(t *testing.T) {
	store := newFakeStore()
	svc := icgapp.NewService(store, &fakePolicyStore{})
	ctx := t.Context()

	if err := svc.LinkEnvWorkspace(ctx, "prod", "W1"); err != nil {
		t.Fatalf("LinkEnvWorkspace: %v", err)
	}
	ok, err := svc.EnvWorkspace(ctx, "W1", "prod")
	if err != nil || !ok {
		t.Fatalf("EnvWorkspace after LinkEnvWorkspace = (%v, %v), want (true, nil)", ok, err)
	}
}

func TestService_LinkEnvWorkspace_RejectsEmptyArgs(t *testing.T) {
	svc := icgapp.NewService(newFakeStore(), &fakePolicyStore{})
	ctx := t.Context()

	cases := []struct{ env, workspaceID string }{
		{"", "W1"},
		{"prod", ""},
		{"", ""},
	}
	for _, c := range cases {
		err := svc.LinkEnvWorkspace(ctx, c.env, c.workspaceID)
		if err == nil {
			t.Errorf("LinkEnvWorkspace(%q, %q) = nil, want an error", c.env, c.workspaceID)
			continue
		}
		if !strings.Contains(err.Error(), "required") {
			t.Errorf("LinkEnvWorkspace(%q, %q) error = %v, want it to mention 'required'", c.env, c.workspaceID, err)
		}
	}
}

func TestFakeStore_EnvWorkspace_RoundTrip(t *testing.T) {
	store := newFakeStore()
	ctx := t.Context()

	if ok, err := store.GetEnvWorkspace(ctx, "W1", "prod"); err != nil || ok {
		t.Fatalf("GetEnvWorkspace unset = (%v, %v), want (false, nil)", ok, err)
	}

	if err := store.SetEnvWorkspace(ctx, "W1", "prod"); err != nil {
		t.Fatalf("SetEnvWorkspace: %v", err)
	}

	if ok, err := store.GetEnvWorkspace(ctx, "W1", "prod"); err != nil || !ok {
		t.Fatalf("GetEnvWorkspace after set = (%v, %v), want (true, nil)", ok, err)
	}

	// Composite-key independence (CD-ICG-WORKSPACE-ID-MANDATORY): two
	// different workspaces claiming the SAME env name is the supported case,
	// not a conflict — each (workspace_id, env) pair is its own row.
	if err := store.SetEnvWorkspace(ctx, "W2", "prod"); err != nil {
		t.Fatalf("SetEnvWorkspace second workspace: %v", err)
	}
	if ok, err := store.GetEnvWorkspace(ctx, "W2", "prod"); err != nil || !ok {
		t.Fatalf("GetEnvWorkspace(W2, prod) after W2 independently claimed it = (%v, %v), want (true, nil)", ok, err)
	}
	if ok, err := store.GetEnvWorkspace(ctx, "W1", "prod"); err != nil || !ok {
		t.Fatalf("GetEnvWorkspace(W1, prod) must remain true after W2 also claimed prod = (%v, %v)", ok, err)
	}

	// Unrelated env stays unmapped.
	if ok, err := store.GetEnvWorkspace(ctx, "W1", "stg"); err != nil || ok {
		t.Fatalf("GetEnvWorkspace for a different env = (%v, %v), want (false, nil)", ok, err)
	}
}
