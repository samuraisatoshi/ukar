package cardtask

import (
	"context"
	"errors"
	"testing"

	domain "github.com/samuraisatoshi/ukar/internal/domain/cardtask"
	"github.com/samuraisatoshi/ukar/internal/domain/provision"
)

// mapTaskRepo is a fake CardTaskRepository keyed by task ID, used to exercise
// dependency lookups (CD-CARDTASK-DEPS-ENFORCE) that fakeTaskRepo (single
// fixed task) cannot express.
type mapTaskRepo struct {
	domain.CardTaskRepository
	tasks map[string]domain.CardTask
}

func (r *mapTaskRepo) Get(_ context.Context, id string) (domain.CardTask, error) {
	t, ok := r.tasks[id]
	if !ok {
		return domain.CardTask{}, domain.ErrNotFound
	}
	return t, nil
}

func (r *mapTaskRepo) Update(_ context.Context, t domain.CardTask) error {
	r.tasks[t.ID] = t
	return nil
}

func taskWith(id string, status domain.TaskStatus, deps ...string) domain.CardTask {
	return domain.CardTask{
		ID:     id,
		CardID: "CD-1",
		Status: status,
		Contract: domain.TaskContract{
			TaskID:       id,
			CardSummary:  "summary",
			Unit:         domain.Unit{Type: "class", Name: "foo.Bar"},
			AllowedTools: []string{"file_read"},
			Dependencies: deps,
		},
	}
}

func newDispatchServiceWithTasks(tasks ...domain.CardTask) (*DispatchService, *mapTaskRepo) {
	repo := &mapTaskRepo{tasks: map[string]domain.CardTask{}}
	for _, t := range tasks {
		repo.tasks[t.ID] = t
	}
	sel := stubSelector{p: stubProvisioner{h: provision.Handle{Kind: provision.KindWorktree, ID: "x", Branch: "b", Path: "/wt/x"}}}
	return NewDispatchService(repo, sel), repo
}

func TestDispatch_DependencyNotValidated_Blocks(t *testing.T) {
	svc, _ := newDispatchServiceWithTasks(
		taskWith("A", domain.StatusDoing),
		taskWith("C", domain.StatusReady, "A"),
	)
	_, err := svc.Dispatch(context.Background(), "C")
	if !errors.Is(err, domain.ErrDependencyNotValidated) {
		t.Fatalf("expected ErrDependencyNotValidated, got: %v", err)
	}
}

func TestDispatch_DependencyValidated_Succeeds(t *testing.T) {
	svc, repo := newDispatchServiceWithTasks(
		taskWith("A", domain.StatusValidated),
		taskWith("C", domain.StatusReady, "A"),
	)
	if _, err := svc.Dispatch(context.Background(), "C"); err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	if repo.tasks["C"].Status != domain.StatusDoing {
		t.Fatalf("C not transitioned to doing: %+v", repo.tasks["C"])
	}
}

func TestDispatch_DependencyNotFound_Propagates(t *testing.T) {
	svc, _ := newDispatchServiceWithTasks(
		taskWith("C", domain.StatusReady, "ghost-task"),
	)
	_, err := svc.Dispatch(context.Background(), "C")
	if !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for missing dependency, got: %v", err)
	}
	if errors.Is(err, domain.ErrDependencyNotValidated) {
		t.Fatalf("missing dependency must not be reported as ErrDependencyNotValidated")
	}
}

// TestDispatch_DependencyChain_ABC covers the AC literally: a chain A -> B -> C
// where C depends on B. Dispatch of C fails while B is not validated and
// succeeds once B becomes validated -- mirroring the same-shaped scenario for A.
func TestDispatch_DependencyChain_ABC(t *testing.T) {
	svc, repo := newDispatchServiceWithTasks(
		taskWith("A", domain.StatusValidated),
		taskWith("B", domain.StatusDoing, "A"),
		taskWith("C", domain.StatusReady, "B"),
	)
	if _, err := svc.Dispatch(context.Background(), "C"); !errors.Is(err, domain.ErrDependencyNotValidated) {
		t.Fatalf("expected C blocked on B, got: %v", err)
	}

	b := repo.tasks["B"]
	b.Status = domain.StatusValidated
	repo.tasks["B"] = b

	if _, err := svc.Dispatch(context.Background(), "C"); err != nil {
		t.Fatalf("expected C dispatchable once B validated, got: %v", err)
	}
}

func TestDispatch_NoDependencies_Unaffected(t *testing.T) {
	svc, repo := newDispatchServiceWithTasks(taskWith("C", domain.StatusReady))
	if _, err := svc.Dispatch(context.Background(), "C"); err != nil {
		t.Fatalf("task with no declared dependencies must dispatch freely: %v", err)
	}
	if repo.tasks["C"].Status != domain.StatusDoing {
		t.Fatalf("C not transitioned to doing: %+v", repo.tasks["C"])
	}
}

