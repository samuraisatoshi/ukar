package cardtask

import (
	"context"
	"strings"
	"testing"

	domain "github.com/samuraisatoshi/ukar/internal/domain/cardtask"
	"github.com/samuraisatoshi/ukar/internal/domain/provision"
)

// fakeTaskRepo embeds the repository interface (nil) and overrides only Get and
// Update — the two methods Dispatch calls.
type fakeTaskRepo struct {
	domain.CardTaskRepository
	task    domain.CardTask
	updated domain.CardTask
}

func (f *fakeTaskRepo) Get(context.Context, string) (domain.CardTask, error) { return f.task, nil }
func (f *fakeTaskRepo) Update(_ context.Context, t domain.CardTask) error    { f.updated = t; return nil }

// stubProvisioner returns a fixed Handle.
type stubProvisioner struct{ h provision.Handle }

func (s stubProvisioner) Kind() provision.Kind                               { return s.h.Kind }
func (s stubProvisioner) Healthy() bool                                      { return true }
func (s stubProvisioner) Provision(_, _, _ string) (provision.Handle, error) { return s.h, nil }
func (s stubProvisioner) RunCmd(provision.Handle, string) (string, error)    { return "", nil }
func (s stubProvisioner) Release(provision.Handle) error                     { return nil }

type stubSelector struct{ p provision.Provisioner }

func (s stubSelector) Pick() provision.Provisioner { return s.p }

func readyTask() domain.CardTask {
	return domain.CardTask{
		ID:     "CT-001",
		CardID: "CD-1",
		Status: domain.StatusReady,
		Contract: domain.TaskContract{
			TaskID:       "CT-001",
			CardSummary:  "summary",
			Unit:         domain.Unit{Type: "class", Name: "foo.Bar"},
			AllowedTools: []string{"file_read"},
		},
	}
}

func dispatchWith(t *testing.T, h provision.Handle) (DispatchResult, *fakeTaskRepo) {
	t.Helper()
	repo := &fakeTaskRepo{task: readyTask()}
	svc := NewDispatchService(repo, stubSelector{p: stubProvisioner{h: h}})
	res, err := svc.Dispatch(context.Background(), "CT-001")
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	return res, repo
}

func TestDispatch_WorktreeHandle(t *testing.T) {
	res, repo := dispatchWith(t, provision.Handle{Kind: provision.KindWorktree, ID: "CT-001", Branch: "ukar/CT-001", Path: "/wt/CT-001"})
	if res.Kind != "worktree" || res.WorktreePath != "/wt/CT-001" || res.EnvID != "" {
		t.Fatalf("worktree result wrong: %+v", res)
	}
	if !strings.Contains(res.Prompt, "Worktree path") || !strings.Contains(res.Prompt, "/wt/CT-001") {
		t.Fatalf("worktree prompt missing path:\n%s", res.Prompt)
	}
	if repo.updated.WorktreePath != "/wt/CT-001" || repo.updated.Status != domain.StatusDoing {
		t.Fatalf("task not persisted as doing with path: %+v", repo.updated)
	}
}
