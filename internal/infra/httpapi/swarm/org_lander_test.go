package swarmhttp

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	swarmapp "github.com/samuraisatoshi/ukar/internal/app/swarm"
	"github.com/samuraisatoshi/ukar/internal/domain/swarm"
)

type httpMemClaims struct{ rows map[string]swarm.CardClaim }

func (r *httpMemClaims) Claim(_ context.Context, c swarm.CardClaim, now time.Time) (swarm.CardClaim, error) {
	k := c.WorkspaceID + "|" + c.CardID
	if ex, ok := r.rows[k]; ok && ex.ClaimedBy != c.ClaimedBy && !ex.IsExpired(now) {
		return swarm.CardClaim{}, swarm.ErrCardAlreadyClaimed
	}
	r.rows[k] = c
	return c, nil
}
func (r *httpMemClaims) Release(_ context.Context, ws, card, actor string, force bool) error {
	k := ws + "|" + card
	ex, ok := r.rows[k]
	if !ok {
		return nil
	}
	if !force && ex.ClaimedBy != actor {
		return swarm.ErrClaimNotOwned
	}
	delete(r.rows, k)
	return nil
}
func (r *httpMemClaims) Get(_ context.Context, ws, card string) (swarm.CardClaim, bool, error) {
	c, ok := r.rows[ws+"|"+card]
	return c, ok, nil
}
func (r *httpMemClaims) ListActive(_ context.Context, ws string, now time.Time) ([]swarm.CardClaim, error) {
	out := make([]swarm.CardClaim, 0)
	for _, c := range r.rows {
		if c.WorkspaceID == ws && !c.IsExpired(now) {
			out = append(out, c)
		}
	}
	return out, nil
}

type httpMemQueue struct {
	order []string
	rows  map[string]swarm.LandingRequest
}

func (r *httpMemQueue) Enqueue(_ context.Context, req swarm.LandingRequest) (swarm.LandingRequest, error) {
	k := req.WorkspaceID + "|" + req.ID
	r.rows[k] = req
	r.order = append(r.order, k)
	return req, nil
}
func (r *httpMemQueue) AcquireNext(_ context.Context, ws, target, lander string, now time.Time) (swarm.LandingRequest, error) {
	for _, row := range r.rows {
		if row.WorkspaceID == ws && row.TargetBranch == target && row.Status == swarm.LandingVerifying {
			return swarm.LandingRequest{}, swarm.ErrLandingSlotBusy
		}
	}
	for _, k := range r.order {
		row := r.rows[k]
		if row.WorkspaceID == ws && row.TargetBranch == target && row.Status == swarm.LandingQueued {
			row.Status = swarm.LandingVerifying
			row.LanderID = lander
			t := now
			row.StartedAt = &t
			r.rows[k] = row
			return row, nil
		}
	}
	return swarm.LandingRequest{}, swarm.ErrLandingNotFound
}
func (r *httpMemQueue) Finish(_ context.Context, ws, id, lander string, st swarm.LandingStatus, g swarm.LandingGateSummary, reason string, now time.Time) (swarm.LandingRequest, error) {
	k := ws + "|" + id
	row, ok := r.rows[k]
	if !ok || row.Status != swarm.LandingVerifying || row.LanderID != lander {
		return swarm.LandingRequest{}, swarm.ErrInvalidLandingTransition
	}
	row.Status, row.GateSummary, row.ErrorReason = st, g, reason
	t := now
	row.FinishedAt = &t
	r.rows[k] = row
	return row, nil
}
func (r *httpMemQueue) GetByID(_ context.Context, ws, id string) (swarm.LandingRequest, bool, error) {
	row, ok := r.rows[ws+"|"+id]
	return row, ok, nil
}
func (r *httpMemQueue) List(_ context.Context, ws, target, status string) ([]swarm.LandingRequest, error) {
	var out []swarm.LandingRequest
	for _, k := range r.order {
		row := r.rows[k]
		if row.WorkspaceID == ws && (target == "" || row.TargetBranch == target) && (status == "" || string(row.Status) == status) {
			out = append(out, row)
		}
	}
	return out, nil
}

func TestOrgLanderHandlers_LifecycleAndAuth(t *testing.T) {
	svc := swarmapp.NewOrgLanderService(&httpMemClaims{rows: map[string]swarm.CardClaim{}}, &httpMemQueue{rows: map[string]swarm.LandingRequest{}})
	mux := http.NewServeMux()
	NewOrgLanderHandlers(svc).WithActorInfoResolver(func(r *http.Request) (string, bool) {
		return r.Header.Get("X-Test-Actor"), r.Header.Get("X-Test-Admin") == "true"
	}).Register(mux)

	post := func(path, ws, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, path, bytes.NewBufferString(body))
		if ws != "" {
			req.Header.Set("X-Ukar-Workspace", ws)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	// Missing workspace fails closed with 400; mismatch fails closed with 403.
	if rec := post("/tools/swarm.claim", "", `{"card_id":"CD-1","actor":"w1"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("missing ws code=%d, want 400", rec.Code)
	}
	if rec := post("/tools/swarm.claim", "ws-a", `{"workspace_id":"ws-b","card_id":"CD-1","actor":"w1"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("mismatch ws code=%d, want 403", rec.Code)
	}
	// Claim + conflict -> 409.
	if rec := post("/tools/swarm.claim", "ws", `{"card_id":"CD-1","actor":"w1","org_role":"executor"}`); rec.Code != http.StatusOK {
		t.Fatalf("claim code=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec := post("/tools/swarm.claim", "ws", `{"card_id":"CD-1","actor":"w2","org_role":"executor"}`); rec.Code != http.StatusConflict {
		t.Fatalf("conflict claim code=%d, want 409", rec.Code)
	}
	// Submit + non-lander claim -> 403.
	sub := post("/tools/swarm.land-submit", "ws", `{"card_id":"CD-1","source_branch":"feat/1","requested_by":"w1"}`)
	if sub.Code != http.StatusOK {
		t.Fatalf("land-submit code=%d body=%s", sub.Code, sub.Body.String())
	}
	var submitted swarm.LandingRequest
	_ = json.Unmarshal(sub.Body.Bytes(), &submitted)
	if rec := post("/tools/swarm.land-claim", "ws", `{"lander_id":"w1","actor_role":"executor"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("non-lander land-claim code=%d, want 403", rec.Code)
	}
	// Lander claim -> 200; missing gates -> 422; all pass -> 200.
	if rec := post("/tools/swarm.land-claim", "ws", `{"lander_id":"lander-1","actor_role":"lander"}`); rec.Code != http.StatusOK {
		t.Fatalf("lander land-claim code=%d body=%s", rec.Code, rec.Body.String())
	}
	finBad := post("/tools/swarm.land-finish", "ws", `{"landing_id":"`+submitted.ID+`","lander_id":"lander-1","actor_role":"lander","action":"land","gates":{"integrated":true}}`)
	if finBad.Code != http.StatusUnprocessableEntity {
		t.Fatalf("missing gates code=%d, want 422", finBad.Code)
	}
	finOK := post("/tools/swarm.land-finish", "ws", `{"landing_id":"`+submitted.ID+`","lander_id":"lander-1","actor_role":"lander","action":"land","gates":{"integrated":true,"review_pass":true,"edges_clean":true,"formal_clean":true}}`)
	if finOK.Code != http.StatusOK {
		t.Fatalf("land-finish ok code=%d body=%s", finOK.Code, finOK.Body.String())
	}
	st := post("/tools/swarm.land-status", "ws", `{}`)
	if st.Code != http.StatusOK {
		t.Fatalf("land-status code=%d", st.Code)
	}
}
