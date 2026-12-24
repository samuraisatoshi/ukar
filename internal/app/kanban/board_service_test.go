package kbapp

import (
	"context"
	"errors"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

// fakeAuthorizer is a simple test double for workspace.Authorizer.
type fakeAuthorizer struct {
	allow bool
	err   error
}

func (f *fakeAuthorizer) IsAuthorized(_ context.Context, _, _ string) (bool, error) {
	return f.allow, f.err
}

func newBoardSvc() (*BoardService, *fakeCardRepo, *fakeBoardRepo) {
	cr := newFakeCardRepo()
	br := &fakeBoardRepo{
		board: kanban.Board{Workspace: "ws-test", Columns: []kanban.Column{
			{Status: kanban.StatusDoing, Title: "Doing", Limit: 2},
			{Status: kanban.StatusReview, Title: "Review", Limit: 0},
			{Status: kanban.StatusDone, Title: "Done", Limit: 0},
		}},
		counts: map[kanban.CardStatus]int{},
	}
	return NewBoardService(cr, cr, br, newFakeSprintRepo(), "ws-test"), cr, br
}


func seed(cr *fakeCardRepo, id string, status kanban.CardStatus) {
	c, _ := kanban.NewCard(id, "", "t", "[[d]]", kanban.PriorityHigh, newClock().Now(), nil)
	c.Status = status
	_ = cr.SaveCard(context.Background(), c)
}

func TestBoardViewGroupingAndDoneFilter(t *testing.T) {
	svc, cr, _ := newBoardSvc()
	ctx := context.Background()
	seed(cr, "CD-1", kanban.StatusDoing)
	seed(cr, "CD-2", kanban.StatusDoing)
	seed(cr, "CD-3", kanban.StatusReview)
	seed(cr, "CD-4", kanban.StatusDone)

	// Without done.
	v, err := svc.View(ctx, false, "")
	if err != nil {
		t.Fatalf("view: %v", err)
	}
	col := map[kanban.CardStatus]ColumnView{}
	for _, c := range v.Columns {
		col[c.Status] = c
	}
	if len(col[kanban.StatusDoing].Cards) != 2 {
		t.Errorf("doing should have 2 cards, got %d", len(col[kanban.StatusDoing].Cards))
	}
	if len(col[kanban.StatusReview].Cards) != 1 {
		t.Errorf("review should have 1 card")
	}
	if len(col[kanban.StatusDone].Cards) != 0 {
		t.Errorf("done column must be empty when includeDone=false")
	}

	// With done.
	v, _ = svc.View(ctx, true, "")
	for _, c := range v.Columns {
		if c.Status == kanban.StatusDone && len(c.Cards) != 1 {
			t.Errorf("done column should have 1 card when includeDone=true")
		}
	}
}

func TestBoardWIPReport(t *testing.T) {
	svc, _, br := newBoardSvc()
	ctx := context.Background()
	br.counts[kanban.StatusDoing] = 3 // over limit 2

	wip, err := svc.WIP(ctx, "")
	if err != nil {
		t.Fatalf("wip: %v", err)
	}
	// Only the limited column (doing) is reported.
	if len(wip) != 1 {
		t.Fatalf("expected 1 limited column, got %d", len(wip))
	}
	if wip[0].Status != kanban.StatusDoing || wip[0].Limit != 2 || wip[0].Count != 3 || !wip[0].Exceeded {
		t.Errorf("wip report wrong: %+v", wip[0])
	}
}

func TestBoardViewCrossWorkspace_Authorized(t *testing.T) {
	svc, cr, _ := newBoardSvc()
	svc.WithAuthorizer(&fakeAuthorizer{allow: true})
	seed(cr, "CD-10", kanban.StatusDoing)

	v, err := svc.View(context.Background(), false, "other-ws")
	if err != nil {
		t.Fatalf("authorized cross-workspace view must succeed: %v", err)
	}
	_ = v
}

func TestBoardViewCrossWorkspace_Denied(t *testing.T) {
	svc, _, _ := newBoardSvc()
	svc.WithAuthorizer(&fakeAuthorizer{allow: false})

	_, err := svc.View(context.Background(), false, "other-ws")
	if !errors.Is(err, workspace.ErrUnauthorized) {
		t.Fatalf("denied cross-workspace view must return ErrUnauthorized, got: %v", err)
	}
}

func TestBoardWIPCrossWorkspace_Denied(t *testing.T) {
	svc, _, _ := newBoardSvc()
	svc.WithAuthorizer(&fakeAuthorizer{allow: false})

	_, err := svc.WIP(context.Background(), "other-ws")
	if !errors.Is(err, workspace.ErrUnauthorized) {
		t.Fatalf("denied cross-workspace wip must return ErrUnauthorized, got: %v", err)
	}
}

func TestBoardViewSameWorkspace_AuthorizerNotCalled(t *testing.T) {
	svc, cr, _ := newBoardSvc()
	// authorizer denies everything — but same workspace must bypass it
	svc.WithAuthorizer(&fakeAuthorizer{allow: false, err: errors.New("should not be called")})
	seed(cr, "CD-20", kanban.StatusDoing)

	_, err := svc.View(context.Background(), false, "ws-test")
	if err != nil {
		t.Fatalf("same workspace must bypass authorizer: %v", err)
	}
}

func TestBoardStatistics(t *testing.T) {
	svc, cr, _ := newBoardSvc()
	ctx := context.Background()
	seed(cr, "CD-1", kanban.StatusDoing)
	seed(cr, "CD-2", kanban.StatusDone)
	seed(cr, "CD-3", kanban.StatusDone)

	st, err := svc.Statistics(ctx)
	if err != nil {
		t.Fatalf("stats: %v", err)
	}
	if st.Total != 3 || st.Done != 2 || st.ByStatus[kanban.StatusDoing] != 1 {
		t.Errorf("stats wrong: %+v", st)
	}
}
