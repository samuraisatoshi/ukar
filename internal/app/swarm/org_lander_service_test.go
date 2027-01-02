package swarmapp

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/swarm"
)

type fixedClock struct{ now time.Time }

func (c *fixedClock) Now() time.Time { return c.now }

type memClaimRepo struct {
	mu   sync.Mutex
	rows map[string]swarm.CardClaim
}

func newMemClaimRepo() *memClaimRepo { return &memClaimRepo{rows: map[string]swarm.CardClaim{}} }

func (r *memClaimRepo) Claim(_ context.Context, claim swarm.CardClaim, now time.Time) (swarm.CardClaim, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	k := claim.WorkspaceID + "|" + claim.CardID
	if existing, ok := r.rows[k]; ok && existing.ClaimedBy != claim.ClaimedBy && !existing.IsExpired(now) {
		return swarm.CardClaim{}, swarm.ErrCardAlreadyClaimed
	}
	r.rows[k] = claim
	return claim, nil
}

func (r *memClaimRepo) Release(_ context.Context, wsID, cardID, actor string, force bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	k := wsID + "|" + cardID
	existing, ok := r.rows[k]
	if !ok {
		return nil
	}
	if !force && existing.ClaimedBy != actor {
		return swarm.ErrClaimNotOwned
	}
	delete(r.rows, k)
	return nil
}

func (r *memClaimRepo) Get(_ context.Context, wsID, cardID string) (swarm.CardClaim, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	c, ok := r.rows[wsID+"|"+cardID]
	return c, ok, nil
}

func (r *memClaimRepo) ListActive(_ context.Context, wsID string, now time.Time) ([]swarm.CardClaim, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]swarm.CardClaim, 0)
	for _, c := range r.rows {
		if c.WorkspaceID == wsID && !c.IsExpired(now) {
			out = append(out, c)
		}
	}
	return out, nil
}

type memLandingRepo struct {
	mu    sync.Mutex
	order []string
	rows  map[string]swarm.LandingRequest
}

func newMemLandingRepo() *memLandingRepo { return &memLandingRepo{rows: map[string]swarm.LandingRequest{}} }

func (r *memLandingRepo) Enqueue(_ context.Context, req swarm.LandingRequest) (swarm.LandingRequest, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	k := req.WorkspaceID + "|" + req.ID
	r.rows[k] = req
	r.order = append(r.order, k)
	return req, nil
}

func (r *memLandingRepo) AcquireNext(_ context.Context, wsID, targetBranch, landerID string, now time.Time) (swarm.LandingRequest, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, row := range r.rows {
		if row.WorkspaceID == wsID && row.TargetBranch == targetBranch && row.Status == swarm.LandingVerifying {
			return swarm.LandingRequest{}, swarm.ErrLandingSlotBusy
		}
	}
	for _, k := range r.order {
		row := r.rows[k]
		if row.WorkspaceID == wsID && row.TargetBranch == targetBranch && row.Status == swarm.LandingQueued {
			row.Status = swarm.LandingVerifying
			row.LanderID = landerID
			t := now
			row.StartedAt = &t
			r.rows[k] = row
			return row, nil
		}
	}
	return swarm.LandingRequest{}, swarm.ErrLandingNotFound
}

func (r *memLandingRepo) Finish(_ context.Context, wsID, id, landerID string, nextStatus swarm.LandingStatus, gates swarm.LandingGateSummary, reason string, now time.Time) (swarm.LandingRequest, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	k := wsID + "|" + id
	row, ok := r.rows[k]
	if !ok {
		return swarm.LandingRequest{}, swarm.ErrLandingNotFound
	}
	if row.Status != swarm.LandingVerifying || row.LanderID != landerID {
		return swarm.LandingRequest{}, swarm.ErrInvalidLandingTransition
	}
	row.Status = nextStatus
	row.GateSummary = gates
	row.ErrorReason = reason
	t := now
	row.FinishedAt = &t
	r.rows[k] = row
	return row, nil
}

func (r *memLandingRepo) GetByID(_ context.Context, wsID, id string) (swarm.LandingRequest, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	row, ok := r.rows[wsID+"|"+id]
	return row, ok, nil
}

func (r *memLandingRepo) List(_ context.Context, wsID, targetBranch, status string) ([]swarm.LandingRequest, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []swarm.LandingRequest
	for _, k := range r.order {
		row := r.rows[k]
		if row.WorkspaceID != wsID {
			continue
		}
		if targetBranch != "" && row.TargetBranch != targetBranch {
			continue
		}
		if status != "" && string(row.Status) != status {
			continue
		}
		out = append(out, row)
	}
	return out, nil
}

func TestOrgLanderService_ClaimsAndSerializedLanding(t *testing.T) {
	clk := &fixedClock{now: time.Date(2027, 1, 2, 10, 0, 0, 0, time.UTC)}
	svc := NewOrgLanderService(newMemClaimRepo(), newMemLandingRepo()).WithClock(clk)
	ctx := context.Background()

	// Claim conflict, same-actor renewal, non-owner release blocked, expired takeover.
	if _, err := svc.Claim(ctx, ClaimInput{WorkspaceID: "ws", CardID: "CD-1", Actor: "w1", OrgRole: "executor", TTL: 10 * time.Minute}); err != nil {
		t.Fatalf("first claim: %v", err)
	}
	if _, err := svc.Claim(ctx, ClaimInput{WorkspaceID: "ws", CardID: "CD-1", Actor: "w2", OrgRole: "executor"}); !errors.Is(err, swarm.ErrCardAlreadyClaimed) {
		t.Fatalf("second actor claim err=%v, want ErrCardAlreadyClaimed", err)
	}
	if err := svc.Release(ctx, "ws", "CD-1", "w2", false); !errors.Is(err, swarm.ErrClaimNotOwned) {
		t.Fatalf("non-owner release err=%v, want ErrClaimNotOwned", err)
	}
	if _, err := svc.Claim(ctx, ClaimInput{WorkspaceID: "ws", CardID: "CD-1", Actor: "w1", OrgRole: "executor", TTL: 10 * time.Minute}); err != nil {
		t.Fatalf("same-actor renewal: %v", err)
	}
	clk.now = clk.now.Add(11 * time.Minute)
	if _, err := svc.Claim(ctx, ClaimInput{WorkspaceID: "ws", CardID: "CD-1", Actor: "w2", OrgRole: "perf_demon"}); err != nil {
		t.Fatalf("expired takeover: %v", err)
	}

	// Queue two cards: CD-1 (perf_demon) and CD-2 (executor).
	l1, err := svc.SubmitLanding(ctx, SubmitLandingInput{WorkspaceID: "ws", CardID: "CD-1", SourceBranch: "feat/1", RequestedBy: "w2"})
	if err != nil || l1.ClaimedRole != swarm.OrgRolePerfDemon {
		t.Fatalf("submit l1: %+v err=%v", l1, err)
	}
	l2, err := svc.SubmitLanding(ctx, SubmitLandingInput{WorkspaceID: "ws", CardID: "CD-2", SourceBranch: "feat/2", RequestedBy: "w3"})
	if err != nil {
		t.Fatalf("submit l2: %v", err)
	}

	// Non-lander role cannot acquire or finish.
	if _, err := svc.ClaimNextLanding(ctx, "ws", "main", "w2", "executor"); !errors.Is(err, swarm.ErrLanderRoleRequired) {
		t.Fatalf("executor claim landing err=%v, want ErrLanderRoleRequired", err)
	}

	// Lander acquires l1; single-writer lock blocks second acquire.
	acq, err := svc.ClaimNextLanding(ctx, "ws", "main", "lander-1", "lander")
	if err != nil || acq.ID != l1.ID {
		t.Fatalf("acquire l1: %+v err=%v", acq, err)
	}
	if _, err := svc.ClaimNextLanding(ctx, "ws", "main", "lander-2", "lander"); !errors.Is(err, swarm.ErrLandingSlotBusy) {
		t.Fatalf("second acquire while verifying err=%v, want ErrLandingSlotBusy", err)
	}

	// Missing gates and missing perf_demon benchmark both block landing.
	if _, err := svc.FinishLanding(ctx, FinishLandingInput{WorkspaceID: "ws", LandingID: l1.ID, LanderID: "lander-1", ActorRole: "lander", Action: "land", Gates: swarm.LandingGateSummary{Integrated: true}}); !errors.Is(err, swarm.ErrLandingGatesFailed) {
		t.Fatalf("missing gates err=%v, want ErrLandingGatesFailed", err)
	}
	allPass := swarm.LandingGateSummary{Integrated: true, ReviewPass: true, EdgesClean: true, FormalClean: true}
	if _, err := svc.FinishLanding(ctx, FinishLandingInput{WorkspaceID: "ws", LandingID: l1.ID, LanderID: "lander-1", ActorRole: "lander", Action: "land", Gates: allPass}); !errors.Is(err, swarm.ErrPerfBenchmarkRequired) {
		t.Fatalf("perf_demon without benchmark err=%v, want ErrPerfBenchmarkRequired", err)
	}

	// Happy-path land auto-releases CD-1 claim and frees the slot for l2.
	allPass.MeasuredBenchmark = true
	if _, err := svc.FinishLanding(ctx, FinishLandingInput{WorkspaceID: "ws", LandingID: l1.ID, LanderID: "lander-1", ActorRole: "lander", Action: "land", Gates: allPass}); err != nil {
		t.Fatalf("land l1: %v", err)
	}
	if _, ok, _ := svc.GetClaim(ctx, "ws", "CD-1"); ok {
		t.Fatalf("CD-1 claim should be auto-released after landing")
	}

	// Acquire and reject l2 cleanly.
	acq2, err := svc.ClaimNextLanding(ctx, "ws", "main", "lander-1", "lander")
	if err != nil || acq2.ID != l2.ID {
		t.Fatalf("acquire l2: %+v err=%v", acq2, err)
	}
	rej, err := svc.FinishLanding(ctx, FinishLandingInput{WorkspaceID: "ws", LandingID: l2.ID, LanderID: "lander-1", ActorRole: "lander", Action: "reject", Reason: "CI red"})
	if err != nil || rej.Status != swarm.LandingRejected {
		t.Fatalf("reject l2: %+v err=%v", rej, err)
	}
}
