package dmapp_test

import (
	"context"
	"testing"

	dmapp "github.com/samuraisatoshi/ukar/internal/app/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

func TestResolveAnalyzeAllTargets_CartesianProduct(t *testing.T) {
	svc := dmapp.NewDomainRootService(&fakeDomainRootRepo{roots: map[string]domainmap.DomainRoot{
		"ws|backend-go":  {WorkspaceID: "ws", Name: "backend-go", Path: "/repo/backend", Language: "go"},
		"ws|frontend-ts": {WorkspaceID: "ws", Name: "frontend-ts", Path: "/repo/frontend", Language: "typescript"},
	}})

	targets, err := dmapp.ResolveAnalyzeAllTargets(context.Background(), svc, "ws",
		[]domainmap.ExtractMode{domainmap.ExtractModeSyntax, domainmap.ExtractModeTypeCheck})
	if err != nil {
		t.Fatalf("ResolveAnalyzeAllTargets: %v", err)
	}
	if len(targets) != 4 {
		t.Fatalf("expected 2 roots x 2 modes = 4 targets, got %d: %+v", len(targets), targets)
	}

	seen := map[string]bool{}
	for _, tg := range targets {
		seen[tg.Name+"|"+string(tg.Mode)] = true
	}
	for _, want := range []string{
		"backend-go|syntax", "backend-go|type_check",
		"frontend-ts|syntax", "frontend-ts|type_check",
	} {
		if !seen[want] {
			t.Errorf("missing target %q in %+v", want, targets)
		}
	}
}

func TestResolveAnalyzeAllTargets_DefaultModeIsSyntax(t *testing.T) {
	svc := dmapp.NewDomainRootService(&fakeDomainRootRepo{roots: map[string]domainmap.DomainRoot{
		"ws|backend-go": {WorkspaceID: "ws", Name: "backend-go", Path: "/repo/backend", Language: "go"},
	}})

	targets, err := dmapp.ResolveAnalyzeAllTargets(context.Background(), svc, "ws", nil)
	if err != nil {
		t.Fatalf("ResolveAnalyzeAllTargets: %v", err)
	}
	if len(targets) != 1 || targets[0].Mode != domainmap.ExtractModeSyntax {
		t.Fatalf("expected 1 target with default syntax mode, got %+v", targets)
	}
}

func TestResolveAnalyzeAllTargets_NoRootsRegistered(t *testing.T) {
	svc := dmapp.NewDomainRootService(&fakeDomainRootRepo{roots: map[string]domainmap.DomainRoot{}})
	targets, err := dmapp.ResolveAnalyzeAllTargets(context.Background(), svc, "ws", nil)
	if err != nil {
		t.Fatalf("ResolveAnalyzeAllTargets: %v", err)
	}
	if len(targets) != 0 {
		t.Errorf("expected empty targets, got %+v", targets)
	}
}
