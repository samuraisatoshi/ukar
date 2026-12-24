package adopr

import (
	"context"
	"errors"
	"fmt"
	"testing"

	domain "github.com/samuraisatoshi/ukar/internal/domain/adopr"
)

// stubADO records the calls that reach ADO. The embedded nil interface panics on any other method.
type stubADO struct {
	domain.ADOClient
	created   int
	completed []domain.MergeOptions
}

func (s *stubADO) CreatePR(context.Context, domain.CreatePRRequest) (domain.PullRequest, error) {
	s.created++
	return domain.PullRequest{ID: 7}, nil
}
func (s *stubADO) CompletePR(_ context.Context, _, _ string, id int, o domain.MergeOptions) (domain.PullRequest, error) {
	s.completed = append(s.completed, o)
	return domain.PullRequest{ID: id}, nil
}

type stubCommits struct {
	heads  map[string]string
	source string // the current source commit of the PR
	reads  int
}

func (c *stubCommits) BranchHead(_ context.Context, _, _, branch string) (string, error) {
	c.reads++
	if h, ok := c.heads[branch]; ok {
		return h, nil
	}
	return "", domain.ErrNotFound
}
func (c *stubCommits) PRCommits(context.Context, string, string, int) (string, string, string, error) {
	c.reads++
	return c.source, "t1", "dev", nil
}

// stubGate covers repo r into dev and refuses the commits in bad.
type stubGate struct {
	bad  map[string]bool
	seen []domain.GateRequest
}

func (g *stubGate) CoversRepo(_, repo string) bool { return repo == "r" }
func (g *stubGate) Covers(_, repo, branch string) bool {
	return repo == "r" && branch == "dev"
}
func (g *stubGate) Check(_ context.Context, req domain.GateRequest) error {
	g.seen = append(g.seen, req)
	if g.bad[req.SourceCommit] {
		return fmt.Errorf("%w: critical rtdb-root-not-open. Fix: close the root", domain.ErrSecurityGate)
	}
	return nil
}

func createReq(repo, target string) domain.CreatePRRequest {
	return domain.CreatePRRequest{ProjectID: "p", RepositoryID: repo, Title: "t", SourceBranch: "feature/x", TargetBranch: target}
}

func TestCreateWithNoGateOrNoCoverMakesNoExtraCall(t *testing.T) {
	ado, commits := &stubADO{}, &stubCommits{}
	if _, err := NewPRService(ado).Create(context.Background(), createReq("r", "dev")); err != nil || ado.created != 1 {
		t.Fatalf("no gate: %v %d", err, ado.created)
	}
	svc := NewPRService(ado).WithSecurityGate(&stubGate{}, commits)
	for _, req := range []domain.CreatePRRequest{createReq("other", "dev"), createReq("r", "feature/y")} {
		if _, err := svc.Create(context.Background(), req); err != nil {
			t.Fatalf("not covered: %v", err)
		}
	}
	if commits.reads != 0 || ado.created != 3 {
		t.Errorf("an uncovered PR must not read commits: reads=%d created=%d", commits.reads, ado.created)
	}
}

func TestCreateIsGatedOnTheSourceHead(t *testing.T) {
	ado, gate := &stubADO{}, &stubGate{bad: map[string]bool{"s-bad": true}}
	commits := &stubCommits{heads: map[string]string{"feature/x": "s-bad", "dev": "t1"}}
	svc := NewPRService(ado).WithSecurityGate(gate, commits)
	_, err := svc.Create(context.Background(), createReq("r", "dev"))
	if !errors.Is(err, domain.ErrSecurityGate) || ado.created != 0 {
		t.Fatalf("a bad head must be refused before ADO: %v created=%d", err, ado.created)
	}
	if gate.seen[0].SourceCommit != "s-bad" || gate.seen[0].TargetCommit != "t1" {
		t.Errorf("the gate must see the source and target heads: %+v", gate.seen[0])
	}
	commits.heads["feature/x"] = "s-good"
	if _, err := svc.Create(context.Background(), createReq("r", "dev")); err != nil || ado.created != 1 {
		t.Errorf("a good head is allowed: %v", err)
	}
	delete(commits.heads, "feature/x")
	if _, err := svc.Create(context.Background(), createReq("r", "dev")); !errors.Is(err, domain.ErrSecurityGate) {
		t.Errorf("a head that cannot be read is a refusal: %v", err)
	}
}

// TestMergeChecksTheNewHeadAfterTheBranchMoves: create passes, a push adds an open rule, merge refuses.
func TestMergeChecksTheNewHeadAfterTheBranchMoves(t *testing.T) {
	ado, gate := &stubADO{}, &stubGate{bad: map[string]bool{"s2": true}}
	commits := &stubCommits{heads: map[string]string{"feature/x": "s1", "dev": "t1"}, source: "s1"}
	svc := NewPRService(ado).WithSecurityGate(gate, commits)
	if _, err := svc.Create(context.Background(), createReq("r", "dev")); err != nil {
		t.Fatalf("create: %v", err)
	}
	commits.source = "s2"
	if _, err := svc.Merge(context.Background(), "p", "r", 7, domain.MergeOptions{}); !errors.Is(err, domain.ErrSecurityGate) || len(ado.completed) != 0 {
		t.Fatalf("merge must judge the new head: %v completed=%d", err, len(ado.completed))
	}
	commits.source = "s3"
	if _, err := svc.Merge(context.Background(), "p", "r", 7, domain.MergeOptions{}); err != nil || ado.completed[0].SourceCommit != "s3" {
		t.Errorf("merge must pin the commit it judged: %v %+v", err, ado.completed)
	}
	if _, err := svc.Merge(context.Background(), "p", "other", 8, domain.MergeOptions{}); err != nil || ado.completed[1].SourceCommit != "" {
		t.Errorf("an uncovered repository merges as before: %v %+v", err, ado.completed)
	}
}
