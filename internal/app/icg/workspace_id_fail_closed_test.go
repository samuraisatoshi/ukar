package icgapp_test

import (
	"context"
	"errors"
	"testing"
	"time"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// TestFailClosed_EmptyWorkspaceID_NeverPersists reproduces the gap found
// after removing resolveWorkspace's bootWS fallback (CD-ICG-WORKSPACE-ID-
// MANDATORY): "" is not NULL, so without an explicit guard a request with
// no resolvable workspace would silently write a phantom workspace_id=''
// row instead of failing. Every write-capable entry point must reject ""
// with icg.ErrInvalidWorkspaceID before touching the store.
func TestFailClosed_EmptyWorkspaceID_NeverPersists(t *testing.T) {
	store := newFakeStore()
	svc := icgapp.NewService(store, &fakePolicyStore{})
	ctx := context.Background()

	if _, err := svc.ComplianceEval(ctx, "", "sess-1", "prod", ""); !errors.Is(err, icg.ErrInvalidWorkspaceID) {
		t.Errorf("ComplianceEval(workspaceID=\"\") error = %v, want ErrInvalidWorkspaceID", err)
	}
	if _, err := svc.ComplianceReport(ctx, "", "sess-1", "prod"); !errors.Is(err, icg.ErrInvalidWorkspaceID) {
		t.Errorf("ComplianceReport(workspaceID=\"\") error = %v, want ErrInvalidWorkspaceID", err)
	}
	if _, err := svc.GraphDiff(ctx, "", "prod", "dev"); !errors.Is(err, icg.ErrInvalidWorkspaceID) {
		t.Errorf("GraphDiff(workspaceID=\"\") error = %v, want ErrInvalidWorkspaceID", err)
	}
	if _, err := svc.GraphView(ctx, "", "sess-1", "prod"); !errors.Is(err, icg.ErrInvalidWorkspaceID) {
		t.Errorf("GraphView(workspaceID=\"\") error = %v, want ErrInvalidWorkspaceID", err)
	}
	if _, err := svc.GateCheck(ctx, "", "sess-1", "prod"); !errors.Is(err, icg.ErrInvalidWorkspaceID) {
		t.Errorf("GateCheck(workspaceID=\"\") error = %v, want ErrInvalidWorkspaceID", err)
	}
	if err := svc.GateOverride(ctx, "", "sess-1", "prod", "because"); !errors.Is(err, icg.ErrInvalidWorkspaceID) {
		t.Errorf("GateOverride(workspaceID=\"\") error = %v, want ErrInvalidWorkspaceID", err)
	}
	if _, err := svc.ListGates(ctx, ""); !errors.Is(err, icg.ErrInvalidWorkspaceID) {
		t.Errorf("ListGates(workspaceID=\"\") error = %v, want ErrInvalidWorkspaceID", err)
	}

	// The real regression: none of the rejected calls above may have left a
	// phantom workspace_id="" row behind — not a gate, not a session marker.
	if store.gate.WorkspaceID != "" || store.gate.Env != "" {
		t.Errorf("a gate row was persisted despite every call being rejected: %+v", store.gate)
	}
}

// TestFailClosed_EmptyWorkspaceID_ReadPaths covers the read-only entry
// points: an unresolvable workspace must surface the same explicit error,
// never a silently-empty result that looks like "nothing exists yet".
func TestFailClosed_EmptyWorkspaceID_ReadPaths(t *testing.T) {
	store := newFakeStore()
	svc := icgapp.NewService(store, &fakePolicyStore{})
	ctx := context.Background()

	if _, err := svc.GetEntity(ctx, "", "prod:bucket:b1"); !errors.Is(err, icg.ErrInvalidWorkspaceID) {
		t.Errorf("GetEntity(workspaceID=\"\") error = %v, want ErrInvalidWorkspaceID", err)
	}
	if _, err := svc.ListEntities(ctx, "", "prod", "", ""); !errors.Is(err, icg.ErrInvalidWorkspaceID) {
		t.Errorf("ListEntities(workspaceID=\"\") error = %v, want ErrInvalidWorkspaceID", err)
	}
	if _, err := svc.EntityHistory(ctx, "", "prod:bucket:b1", 0, time.Time{}); !errors.Is(err, icg.ErrInvalidWorkspaceID) {
		t.Errorf("EntityHistory(workspaceID=\"\") error = %v, want ErrInvalidWorkspaceID", err)
	}
}
