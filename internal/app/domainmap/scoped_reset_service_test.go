package dmapp_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	dmapp "github.com/samuraisatoshi/ukar/internal/app/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// Rules under test: 12-Scope-Docs/CD-DOMAINMAP-RESET-SCOPED.md (Decisions 3 and 4, Terminology).

type purgerFake struct {
	calls  int
	apply  bool
	report domainmap.VectorPurgeReport
	err    error
}

func (f *purgerFake) PurgeGhostVectors(_ context.Context, ws string, apply bool) (domainmap.VectorPurgeReport, error) {
	f.calls, f.apply = f.calls+1, apply
	r := f.report
	r.WorkspaceID, r.Applied = ws, apply
	return r, f.err
}

func (fx *orphanFixture) scoped(p domainmap.VectorPurger) *dmapp.ScopedResetService {
	svc := dmapp.NewScopedResetService(fx.scopes, fx.roots,
		func(context.Context, string) (string, error) { return fx.dir, fx.dirErr },
		func(path string) (string, error) {
			if resolved, ok := fx.links[path]; ok {
				return resolved, nil
			}
			return "", errors.New("unresolvable")
		},
		fx.pruner)
	if p != nil {
		svc.SetVectorPurger(p)
	}
	return svc
}

func removedLayer(root string) domainmap.OrphanPruneReport {
	return domainmap.OrphanPruneReport{Layers: []domainmap.PrunedLayer{domainmap.NewPrunedLayer(layerKey(root))}}
}

func TestScopedReset_OnlyTheSelectedRootsLayersReachThePruner(t *testing.T) {
	fx := newOrphanFixture([]string{"/repo/backend", "/repo/web", "/gone"}, []string{"/repo/backend", "/repo/web"}, "/repo")

	report, err := fx.scoped(nil).Run(context.Background(), "ws", dmapp.RootSelector{Root: "/repo/backend"}, true)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if want := []string{layerKey("/repo/backend")}; !reflect.DeepEqual(fx.pruner.keys, want) || !fx.pruner.apply {
		t.Fatalf("pruner keys=%v apply=%v, want %v apply: another root's layer (or an orphan) must never be sent", fx.pruner.keys, fx.pruner.apply, want)
	}
	if report.WorkspaceID != "ws" || !report.Applied {
		t.Errorf("report = %+v, want the pruner's report passed through", report)
	}
}

func TestScopedReset_SpellingAndCaseOfThePathDoNotMatter(t *testing.T) {
	fx := newOrphanFixture([]string{"/repo/backend"}, []string{"/repo/backend"}, "/repo")
	if _, err := fx.scoped(nil).Run(context.Background(), "ws", dmapp.RootSelector{Root: "/REPO/Backend/"}, false); err != nil {
		t.Fatalf("run: %v", err)
	}
	if want := []string{layerKey("/repo/backend")}; !reflect.DeepEqual(fx.pruner.keys, want) {
		t.Fatalf("keys = %v, want %v", fx.pruner.keys, want)
	}
}

func TestScopedReset_WorkspaceDirectoryCountsAsRegistered(t *testing.T) {
	fx := newOrphanFixture([]string{"/repo"}, nil, "/repo")
	if _, err := fx.scoped(nil).Run(context.Background(), "ws", dmapp.RootSelector{Root: "/repo"}, false); err != nil {
		t.Fatalf("the workspace directory is a registered layer root, got %v", err)
	}
	if !fx.pruner.called {
		t.Fatal("the workspace-directory layer must reach the pruner")
	}
}

func TestScopedReset_RootNameInheritsItsRegisteredLanguageUnlessOverridden(t *testing.T) {
	fx := newOrphanFixture([]string{"/repo/api"}, []string{"/repo/api"}, "/repo")
	fx.roots.roots[0].Language = "go"
	tsKey := domainmap.ComputeScopeKey("/repo/api", "typescript", domainmap.ExtractModeSyntax)
	fx.scopes.states = append(fx.scopes.states, domainmap.ScopeState{ScopeKey: tsKey})

	if _, err := fx.scoped(nil).Run(context.Background(), "ws", dmapp.RootSelector{RootName: "r0"}, true); err != nil {
		t.Fatalf("run: %v", err)
	}
	if want := []string{layerKey("/repo/api")}; !reflect.DeepEqual(fx.pruner.keys, want) {
		t.Fatalf("keys = %v, want only the go layer %v", fx.pruner.keys, want)
	}

	if _, err := fx.scoped(nil).Run(context.Background(), "ws", dmapp.RootSelector{RootName: "r0", Language: "typescript"}, true); err != nil {
		t.Fatalf("run: %v", err)
	}
	if want := []string{tsKey}; !reflect.DeepEqual(fx.pruner.keys, want) {
		t.Fatalf("keys = %v, want the explicit language %v", fx.pruner.keys, want)
	}
}

func TestScopedReset_UnknownSelectorsAreErrorsNotSilentNoOps(t *testing.T) {
	fx := newOrphanFixture([]string{"/repo/backend", "/gone"}, []string{"/repo/backend"}, "/repo")
	for name, sel := range map[string]dmapp.RootSelector{
		"unknown name":      {RootName: "nope"},
		"unregistered path": {Root: "/gone"},
	} {
		_, err := fx.scoped(nil).Run(context.Background(), "ws", sel, true)
		if !errors.Is(err, dmapp.ErrRootSelectorUnknown) {
			t.Errorf("%s: err = %v, want ErrRootSelectorUnknown", name, err)
		}
	}
	if fx.pruner.called {
		t.Fatal("an unmatched selector must delete nothing")
	}
}

func TestScopedReset_InvalidSelectorsFailBeforeAnyRead(t *testing.T) {
	fx := newOrphanFixture([]string{"/repo"}, []string{"/repo"}, "/repo")
	for name, sel := range map[string]dmapp.RootSelector{
		"neither root nor name": {},
		"both root and name":    {Root: "/repo", RootName: "r0"},
		"unknown mode":          {Root: "/repo", Mode: "deep"},
	} {
		_, err := fx.scoped(nil).Run(context.Background(), "ws", sel, true)
		if !errors.Is(err, dmapp.ErrRootSelectorInvalid) {
			t.Errorf("%s: err = %v, want ErrRootSelectorInvalid", name, err)
		}
	}
	if fx.pruner.called || len(fx.calls.order) != 0 {
		t.Fatalf("invalid selectors must not read or delete anything (reads: %v)", fx.calls.order)
	}
}

func TestScopedReset_RegisteredRootWithoutLayersIsAnEmptyReport(t *testing.T) {
	fx := newOrphanFixture(nil, []string{"/repo/backend"}, "/repo")
	report, err := fx.scoped(nil).Run(context.Background(), "ws", dmapp.RootSelector{Root: "/repo/backend"}, true)
	if err != nil || fx.pruner.called || !report.Applied || len(report.Layers) != 0 {
		t.Fatalf("report=%+v err=%v called=%v, want an empty applied report and no prune", report, err, fx.pruner.called)
	}
}

func TestScopedReset_ApplyPurgesGhostVectorsPreviewNever(t *testing.T) {
	fx := newOrphanFixture([]string{"/repo/backend"}, []string{"/repo/backend"}, "/repo")
	fx.pruner.report = removedLayer("/repo/backend")
	p := &purgerFake{report: domainmap.VectorPurgeReport{EntityVectors: 7, CorpusVectors: 2}}

	preview, err := fx.scoped(p).Run(context.Background(), "ws", dmapp.RootSelector{Root: "/repo/backend"}, false)
	if err != nil || p.calls != 0 || preview.Vectors != nil {
		t.Fatalf("preview: err=%v purges=%d vectors=%v, want no purge", err, p.calls, preview.Vectors)
	}

	applied, err := fx.scoped(p).Run(context.Background(), "ws", dmapp.RootSelector{Root: "/repo/backend"}, true)
	if err != nil || p.calls != 1 || !p.apply {
		t.Fatalf("apply: err=%v purges=%d apply=%v, want exactly one applied purge", err, p.calls, p.apply)
	}
	if applied.Vectors == nil || applied.Vectors.EntityVectors != 7 || applied.Vectors.CorpusVectors != 2 {
		t.Errorf("vectors = %+v, want the purge report attached", applied.Vectors)
	}
}

func TestScopedReset_PurgeFailureIsReportedAndTheRemovalKept(t *testing.T) {
	fx := newOrphanFixture([]string{"/repo/backend"}, []string{"/repo/backend"}, "/repo")
	fx.pruner.report = removedLayer("/repo/backend")
	p := &purgerFake{err: errors.New("db down")}

	report, err := fx.scoped(p).Run(context.Background(), "ws", dmapp.RootSelector{Root: "/repo/backend"}, true)
	if !errors.Is(err, domainmap.ErrVectorPurgeFailed) {
		t.Fatalf("err = %v, want ErrVectorPurgeFailed: a purge failure must not be hidden", err)
	}
	if len(report.Layers) != 1 {
		t.Errorf("report = %+v, want the removal report kept next to the error", report)
	}
}

func TestScopedReset_NothingRemovedMeansNothingToPurge(t *testing.T) {
	fx := newOrphanFixture([]string{"/repo/backend"}, []string{"/repo/backend"}, "/repo")
	p := &purgerFake{}
	if _, err := fx.scoped(p).Run(context.Background(), "ws", dmapp.RootSelector{Root: "/repo/backend"}, true); err != nil || p.calls != 0 {
		t.Fatalf("err=%v purges=%d, want no purge when the prune removed no layer (all blocked)", err, p.calls)
	}
}

func TestOrphanScopeService_ApplyPurgesGhostVectors(t *testing.T) {
	fx := newOrphanFixture([]string{"/gone"}, []string{"/repo"}, "/repo")
	fx.pruner.report = removedLayer("/gone")
	p := &purgerFake{report: domainmap.VectorPurgeReport{EntityVectors: 5}}
	svc := fx.service()
	svc.SetVectorPurger(p)

	report, err := svc.Run(context.Background(), "ws", true)
	if err != nil || p.calls != 1 || report.Vectors == nil || report.Vectors.EntityVectors != 5 {
		t.Fatalf("report=%+v err=%v purges=%d, want one purge attached to the report", report, err, p.calls)
	}

	p.err = errors.New("db down")
	if _, err := svc.Run(context.Background(), "ws", true); !errors.Is(err, domainmap.ErrVectorPurgeFailed) {
		t.Fatalf("err = %v, want ErrVectorPurgeFailed", err)
	}

	p.err, p.calls = nil, 0
	if _, err := svc.Run(context.Background(), "ws", false); err != nil || p.calls != 0 {
		t.Fatalf("preview: err=%v purges=%d, want none", err, p.calls)
	}
}
