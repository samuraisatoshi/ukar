package docsummaryhttp

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"

	app "github.com/samuraisatoshi/ukar/internal/app/docsummary"
	ds "github.com/samuraisatoshi/ukar/internal/domain/docsummary"
)

// fakeResolver records the calls of the roots adapter.
type fakeResolver struct {
	roots []string
	err   error
	calls int
	gotID string
}

var _ GroupRootsResolver = (*fakeResolver)(nil)

func (f *fakeResolver) RootsForWorkspace(_ context.Context, id string) ([]string, error) {
	f.calls++
	f.gotID = id
	return f.roots, f.err
}

func newRoots(t *testing.T, r GroupRootsResolver) *WorkspaceRoots {
	t.Helper()
	w, err := NewWorkspaceRoots(r)
	if err != nil {
		t.Fatalf("NewWorkspaceRoots: %v", err)
	}
	return w
}

func TestWorkspaceIDRoundTrip(t *testing.T) {
	ctx := WithWorkspaceID(context.Background(), "WS-1")
	if id, ok := WorkspaceIDFrom(ctx); !ok || id != "WS-1" {
		t.Errorf("WorkspaceIDFrom = %q, %v, want WS-1 and true", id, ok)
	}
	if id, ok := WorkspaceIDFrom(WithWorkspaceID(ctx, "WS-2")); !ok || id != "WS-2" {
		t.Errorf("a second id must replace the first: got %q, %v", id, ok)
	}
}

func TestWorkspaceIDFromAbsentOrEmptyIsFalse(t *testing.T) {
	for name, ctx := range map[string]context.Context{
		"no id":    context.Background(),
		"empty id": WithWorkspaceID(context.Background(), ""),
	} {
		if id, ok := WorkspaceIDFrom(ctx); ok || id != "" {
			t.Errorf("%s: WorkspaceIDFrom = %q, %v, want an empty id and false", name, id, ok)
		}
	}
}

func TestNewWorkspaceRootsRejectsNilResolver(t *testing.T) {
	w, err := NewWorkspaceRoots(nil)
	if !errors.Is(err, ds.ErrInvalid) || w != nil {
		t.Fatalf("NewWorkspaceRoots(nil) = %v, %v, want a nil value and ds.ErrInvalid", w, err)
	}
}

// WorkspaceRoots must fit the RootsProvider port of the source reader. The test keeps its own copy of the shape.
func TestWorkspaceRootsFitsTheReaderPort(t *testing.T) {
	var _ interface {
		Roots(ctx context.Context) ([]string, error)
	} = (*WorkspaceRoots)(nil)
}

func TestRootsPassesTheContextIDToTheResolver(t *testing.T) {
	res := &fakeResolver{roots: []string{"/ws", "/ext"}}
	got, err := newRoots(t, res).Roots(WithWorkspaceID(context.Background(), "WS-9"))
	if err != nil {
		t.Fatalf("Roots: %v", err)
	}
	if res.gotID != "WS-9" || res.calls != 1 || !reflect.DeepEqual(got, []string{"/ws", "/ext"}) {
		t.Errorf("resolver id %q calls %d, roots %v, want WS-9, 1 and [/ws /ext]", res.gotID, res.calls, got)
	}
	got[0] = "/changed"
	if res.roots[0] != "/ws" {
		t.Error("the caller changed the slice of the resolver: Roots must give a copy")
	}
}

func TestRootsWithoutIDIsInvalidAndSkipsTheResolver(t *testing.T) {
	for name, ctx := range map[string]context.Context{
		"no id":    context.Background(),
		"empty id": WithWorkspaceID(context.Background(), ""),
	} {
		res := &fakeResolver{roots: []string{"/default"}}
		roots, err := newRoots(t, res).Roots(ctx)
		if !errors.Is(err, ds.ErrInvalid) || roots != nil || res.calls != 0 {
			t.Errorf("%s: Roots = %v, %v with %d resolver calls, want nil, ds.ErrInvalid and 0 calls", name, roots, err, res.calls)
		}
	}
}

func TestRootsKeepsTheResolverCause(t *testing.T) {
	cause := errors.New("registry is down")
	_, err := newRoots(t, &fakeResolver{err: cause}).Roots(WithWorkspaceID(context.Background(), "WS-3"))
	if !errors.Is(err, cause) || !strings.Contains(err.Error(), "WS-3") {
		t.Errorf("error %v must wrap the cause and name the workspace", err)
	}
	if errors.Is(err, ds.ErrInvalid) {
		t.Errorf("a resolver failure is not an invalid request: %v", err)
	}
}

func TestRootsOfAWorkspaceWithNoRootIsInvalid(t *testing.T) {
	_, err := newRoots(t, &fakeResolver{}).Roots(WithWorkspaceID(context.Background(), "WS-4"))
	if !errors.Is(err, ds.ErrInvalid) || !strings.Contains(err.Error(), "WS-4") {
		t.Errorf("error %v must wrap ds.ErrInvalid and name the workspace", err)
	}
}

// rootsReader is a SourceReader that needs the roots first, as the file reader does.
type rootsReader struct{ roots *WorkspaceRoots }

func (r rootsReader) Read(ctx context.Context, _ string) (ds.Source, error) {
	if _, err := r.roots.Roots(ctx); err != nil {
		return ds.Source{}, fmt.Errorf("docsummary source: workspace roots: %w", err)
	}
	return ds.Source{}, fmt.Errorf("docsummary source: read: %w", ds.ErrSourceNotFound)
}

// overviewHandler answers the overview type. The test never reaches it.
type overviewHandler struct{}

func (overviewHandler) Type() ds.SummaryType { return ds.TypeOverview }
func (overviewHandler) Handle(context.Context, ds.Source, app.Request) (ds.Summary, error) {
	return ds.Summary{}, errors.New("the test must not reach the handler")
}

// endToEndMux wires the real application Service to the roots adapter, as the composition root does.
func endToEndMux(t *testing.T, res *fakeResolver) *http.ServeMux {
	t.Helper()
	svc, err := app.NewService(rootsReader{roots: newRoots(t, res)}, overviewHandler{})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	return newMux(t, svc)
}

const overviewBody = `{"target":"docs/a.md","type":"overview"}`

func TestMissingWorkspaceHeaderIsBadRequestEndToEnd(t *testing.T) {
	res := &fakeResolver{roots: []string{"/default"}}
	rec := do(endToEndMux(t, res), overviewBody, "")
	if rec.Code != http.StatusBadRequest || res.calls != 0 {
		t.Fatalf("status = %d, resolver calls = %d, want 400 and 0: there is no default path", rec.Code, res.calls)
	}
	if msg := errorBody(t, rec); !strings.Contains(msg, workspaceHeader) {
		t.Errorf("error %q does not name the header %s", msg, workspaceHeader)
	}
}

func TestWorkspaceHeaderReachesTheResolverEndToEnd(t *testing.T) {
	res := &fakeResolver{roots: []string{"/ws"}}
	rec := do(endToEndMux(t, res), overviewBody, "WS-7")
	if rec.Code != http.StatusNotFound || res.gotID != "WS-7" || res.calls != 1 {
		t.Errorf("status = %d, resolver id %q, calls %d, want 404, WS-7 and 1", rec.Code, res.gotID, res.calls)
	}
}

func TestResolverFailureIsServerErrorEndToEnd(t *testing.T) {
	rec := do(endToEndMux(t, &fakeResolver{err: errors.New("registry is down")}), overviewBody, "WS-7")
	if rec.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want 500", rec.Code)
	}
	errorBody(t, rec)
}
