package dmapp_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"

	dmapp "github.com/samuraisatoshi/ukar/internal/app/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// Rules under test: 12-Scope-Docs/CD-DOMAINMAP-ORPHAN-SCOPE-GC.md.

type orphanCalls struct{ order []string }

type orphanScopes struct {
	calls  *orphanCalls
	states []domainmap.ScopeState
	err    error
}

func (f *orphanScopes) GetAll(context.Context, string) ([]domainmap.ScopeState, error) {
	f.calls.order = append(f.calls.order, "scopes")
	return f.states, f.err
}

func (f *orphanScopes) Save(context.Context, domainmap.ScopeState) error { return nil }

type orphanRoots struct {
	calls *orphanCalls
	roots []domainmap.DomainRoot
	err   error
}

func (f *orphanRoots) ListRoots(context.Context, string) ([]domainmap.DomainRoot, error) {
	f.calls.order = append(f.calls.order, "roots")
	return f.roots, f.err
}

type orphanPruner struct {
	called bool
	keys   []string
	apply  bool
	report domainmap.OrphanPruneReport
	err    error
}

func (f *orphanPruner) PruneOrphanScopes(_ context.Context, ws string, keys []string, apply bool) (domainmap.OrphanPruneReport, error) {
	f.called, f.keys, f.apply = true, keys, apply
	r := f.report
	r.WorkspaceID, r.Applied = ws, apply
	return r, f.err
}

type orphanFixture struct {
	calls  *orphanCalls
	scopes *orphanScopes
	roots  *orphanRoots
	pruner *orphanPruner
	dir    string
	dirErr error
	links  map[string]string
}

func newOrphanFixture(layerRoots []string, registered []string, dir string) *orphanFixture {
	calls := &orphanCalls{}
	fx := &orphanFixture{calls: calls, dir: dir, pruner: &orphanPruner{}, links: map[string]string{}}
	var states []domainmap.ScopeState
	for _, r := range layerRoots {
		states = append(states, domainmap.ScopeState{ScopeKey: domainmap.ComputeScopeKey(r, "go", domainmap.ExtractModeSyntax)})
	}
	fx.scopes = &orphanScopes{calls: calls, states: states}
	var roots []domainmap.DomainRoot
	for i, p := range registered {
		roots = append(roots, domainmap.DomainRoot{Name: fmt.Sprintf("r%d", i), Path: p})
	}
	fx.roots = &orphanRoots{calls: calls, roots: roots}
	return fx
}

func (fx *orphanFixture) service() *dmapp.OrphanScopeService {
	return dmapp.NewOrphanScopeService(fx.scopes, fx.roots,
		func(context.Context, string) (string, error) { return fx.dir, fx.dirErr },
		func(p string) (string, error) {
			if resolved, ok := fx.links[p]; ok {
				return resolved, nil
			}
			return "", errors.New("unresolvable")
		},
		fx.pruner)
}

func layerKey(root string) string {
	return domainmap.ComputeScopeKey(root, "go", domainmap.ExtractModeSyntax)
}

func TestOrphanScopeService_OnlyUnregisteredRootsAreSentToThePruner(t *testing.T) {
	fx := newOrphanFixture([]string{"/repo/backend", "/repo", "/repo/.ukar/worktrees/CD-1"}, []string{"/repo/backend"}, "/repo")

	report, err := fx.service().Run(context.Background(), "ws", true)
	if err != nil {
		t.Fatalf("run: %v", err)
	}

	want := []string{layerKey("/repo/.ukar/worktrees/CD-1")}
	if !fx.pruner.called || !reflect.DeepEqual(fx.pruner.keys, want) || !fx.pruner.apply {
		t.Fatalf("pruner got keys=%v apply=%v called=%v, want %v apply", fx.pruner.keys, fx.pruner.apply, fx.pruner.called, want)
	}
	if report.WorkspaceID != "ws" || !report.Applied {
		t.Errorf("report = %+v, want the pruner's report passed through", report)
	}
}

func TestOrphanScopeService_LayersAreReadBeforeRoots(t *testing.T) {
	fx := newOrphanFixture([]string{"/gone"}, []string{"/repo"}, "/repo")
	if _, err := fx.service().Run(context.Background(), "ws", false); err != nil {
		t.Fatalf("run: %v", err)
	}
	if !reflect.DeepEqual(fx.calls.order, []string{"scopes", "roots"}) {
		t.Fatalf("call order = %v; layers must be read before roots so a concurrently added root can only make the run keep more", fx.calls.order)
	}
}

func TestOrphanScopeService_WorkspaceDirectoryLayerKeptWithoutRegisteredRoots(t *testing.T) {
	fx := newOrphanFixture([]string{"/repo", "/gone"}, nil, "/repo")
	if _, err := fx.service().Run(context.Background(), "ws", true); err != nil {
		t.Fatalf("run: %v", err)
	}
	if want := []string{layerKey("/gone")}; !reflect.DeepEqual(fx.pruner.keys, want) {
		t.Fatalf("keys = %v, want %v: the workspace-directory layer must be kept", fx.pruner.keys, want)
	}
}

func TestOrphanScopeService_SamePathUnderTwoLanguagesStaysRegistered(t *testing.T) {
	fx := newOrphanFixture([]string{"/repo/api"}, []string{"/repo/api", "/repo/api"}, "/repo")
	fx.roots.roots[0].Language, fx.roots.roots[1].Language = "go", "typescript"
	fx.roots.roots = fx.roots.roots[:1] // one of the two registrations is removed

	if _, err := fx.service().Run(context.Background(), "ws", true); err != nil {
		t.Fatalf("run: %v", err)
	}
	if fx.pruner.called {
		t.Fatalf("the path is still registered through the other registration, nothing to prune, got %v", fx.pruner.keys)
	}
}

func TestOrphanScopeService_ResolvedAndTypedFormsBothCount(t *testing.T) {
	// The layer stores the resolved path; the registered root keeps the link.
	fx := newOrphanFixture([]string{"/real/backend", "/moved/away"}, []string{"/link/backend", "/broken/link"}, "")
	fx.links["/link/backend"] = "/real/backend"

	if _, err := fx.service().Run(context.Background(), "ws", true); err != nil {
		t.Fatalf("run: %v", err)
	}
	if want := []string{layerKey("/moved/away")}; !reflect.DeepEqual(fx.pruner.keys, want) {
		t.Fatalf("keys = %v, want %v: the symlinked root's layer must be kept", fx.pruner.keys, want)
	}

	// A registered path that cannot be resolved still counts through its typed form.
	fx2 := newOrphanFixture([]string{"/broken/link"}, []string{"/broken/link"}, "")
	if _, err := fx2.service().Run(context.Background(), "ws", true); err != nil || fx2.pruner.called {
		t.Fatalf("unresolvable registered path must keep its layer, called=%v err=%v", fx2.pruner.called, err)
	}
}

func TestOrphanScopeService_NothingOrphanDoesNotCallThePruner(t *testing.T) {
	fx := newOrphanFixture([]string{"/repo"}, nil, "/repo")
	report, err := fx.service().Run(context.Background(), "ws", false)
	if err != nil || fx.pruner.called {
		t.Fatalf("called=%v err=%v, want no pruner call", fx.pruner.called, err)
	}
	if report.WorkspaceID != "ws" || report.Applied || len(report.Layers) != 0 {
		t.Errorf("report = %+v, want an empty preview report", report)
	}
}

func TestOrphanScopeService_PreviewIsForwardedAsPreview(t *testing.T) {
	fx := newOrphanFixture([]string{"/gone"}, nil, "/repo")
	if _, err := fx.service().Run(context.Background(), "ws", false); err != nil {
		t.Fatalf("run: %v", err)
	}
	if !fx.pruner.called || fx.pruner.apply {
		t.Fatalf("called=%v apply=%v, want a preview call", fx.pruner.called, fx.pruner.apply)
	}
}

func TestOrphanScopeService_ErrorsPropagateAndNothingIsPruned(t *testing.T) {
	boom := errors.New("boom")
	cases := map[string]func(*orphanFixture){
		"layers":    func(fx *orphanFixture) { fx.scopes.err = boom },
		"roots":     func(fx *orphanFixture) { fx.roots.err = boom },
		"directory": func(fx *orphanFixture) { fx.dirErr = boom },
		"pruner":    func(fx *orphanFixture) { fx.pruner.err = boom },
	}
	for name, arrange := range cases {
		t.Run(name, func(t *testing.T) {
			fx := newOrphanFixture([]string{"/gone"}, nil, "/repo")
			arrange(fx)
			if _, err := fx.service().Run(context.Background(), "ws", true); !errors.Is(err, boom) {
				t.Fatalf("err = %v, want it to wrap the cause", err)
			}
			if name != "pruner" && fx.pruner.called {
				t.Error("nothing may be pruned when planning failed")
			}
		})
	}
}

func TestOrphanScopeService_WorkspaceNotFoundAndConflictSurface(t *testing.T) {
	fx := newOrphanFixture([]string{"/gone"}, nil, "")
	fx.dirErr = domainmap.ErrNotFound
	if _, err := fx.service().Run(context.Background(), "ws", true); !errors.Is(err, domainmap.ErrNotFound) || fx.pruner.called {
		t.Fatalf("err=%v called=%v, want ErrNotFound and no prune", err, fx.pruner.called)
	}

	fx = newOrphanFixture([]string{"/gone"}, nil, "/repo")
	fx.pruner.err = domainmap.ErrPruneConflict
	if _, err := fx.service().Run(context.Background(), "ws", true); !errors.Is(err, domainmap.ErrPruneConflict) {
		t.Fatalf("err = %v, want ErrPruneConflict to stay detectable", err)
	}
}

func TestOrphanScopeService_NotFullyWired(t *testing.T) {
	var svc *dmapp.OrphanScopeService
	if _, err := svc.Run(context.Background(), "ws", true); !errors.Is(err, dmapp.ErrOrphanScopeUnavailable) {
		t.Fatalf("nil service err = %v, want ErrOrphanScopeUnavailable", err)
	}
	partial := dmapp.NewOrphanScopeService(nil, nil, nil, nil, nil)
	if _, err := partial.Run(context.Background(), "ws", true); !errors.Is(err, dmapp.ErrOrphanScopeUnavailable) {
		t.Fatalf("partial service err = %v, want ErrOrphanScopeUnavailable", err)
	}
}
