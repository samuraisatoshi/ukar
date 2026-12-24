package contracthttp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	appcontract "github.com/samuraisatoshi/ukar/internal/app/contract"
	domain "github.com/samuraisatoshi/ukar/internal/domain/contract"
)

type fakeGateCheckContractRepo struct {
	domain.ContractRepository
	contracts map[string]domain.Contract
}

func (f *fakeGateCheckContractRepo) Get(_ context.Context, id string) (domain.Contract, error) {
	c, ok := f.contracts[id]
	if !ok {
		return domain.Contract{}, domain.ErrNotFound
	}
	return c, nil
}

type fakeGateEvaluator struct {
	result       appcontract.GateResult
	err          error
	calledResult appcontract.ChangeResult
}

func (f *fakeGateEvaluator) Evaluate(_ context.Context, _ domain.Contract, result appcontract.ChangeResult) (appcontract.GateResult, error) {
	f.calledResult = result
	if f.err != nil {
		return appcontract.GateResult{}, f.err
	}
	return f.result, nil
}

func postGateCheck(t *testing.T, h *ContractGateCheckHandlers, req gateCheckReq) *httptest.ResponseRecorder {
	t.Helper()
	body, _ := json.Marshal(req)
	r := httptest.NewRequest(http.MethodPost, "/tools/contract.gate-check", bytes.NewReader(body))
	w := httptest.NewRecorder()
	h.handleGateCheck(w, r)
	return w
}

func TestHandleGateCheck_Blocked_ReturnsEvidenceAndPlan(t *testing.T) {
	repo := &fakeGateCheckContractRepo{contracts: map[string]domain.Contract{"c1": {ID: "c1"}}}
	evaluator := &fakeGateEvaluator{result: appcontract.GateResult{
		Decision: appcontract.GateBlocked, Evidence: []string{"workspace:BACK-END"},
		ConsumerCount: 1, SuggestedVersion: "2.0.0", Plan: "bump para major",
	}}
	h := NewContractGateCheckHandlers(repo, evaluator)

	w := postGateCheck(t, h, gateCheckReq{ContractID: "c1", Breaking: false})
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", w.Code, w.Body.String())
	}
	var got gateCheckResp
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if !got.Blocked || got.AdvisoryOnly {
		t.Fatalf("got = %+v, want blocked=true advisory_only=false", got)
	}
	if got.SuggestedVersion != "2.0.0" || got.Plan == "" {
		t.Fatalf("got = %+v, want suggested_version/plan populated", got)
	}
	if evaluator.calledResult.Breaking != false || !evaluator.calledResult.Changed {
		t.Fatalf("Evaluate called with %+v, want Changed=true Breaking=false", evaluator.calledResult)
	}
}

func TestHandleGateCheck_AdvisoryOnly_WhenNoEvidence(t *testing.T) {
	repo := &fakeGateCheckContractRepo{contracts: map[string]domain.Contract{"c1": {ID: "c1"}}}
	evaluator := &fakeGateEvaluator{result: appcontract.GateResult{Decision: appcontract.GateAdvisory}}
	h := NewContractGateCheckHandlers(repo, evaluator)

	w := postGateCheck(t, h, gateCheckReq{ContractID: "c1"})
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", w.Code, w.Body.String())
	}
	var got gateCheckResp
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if got.Blocked || !got.AdvisoryOnly {
		t.Fatalf("got = %+v, want blocked=false advisory_only=true", got)
	}
}

func TestHandleGateCheck_PassesRequestBreakingThrough_True(t *testing.T) {
	repo := &fakeGateCheckContractRepo{contracts: map[string]domain.Contract{"c1": {ID: "c1"}}}
	evaluator := &fakeGateEvaluator{result: appcontract.GateResult{Decision: appcontract.GateAdvisory}}
	h := NewContractGateCheckHandlers(repo, evaluator)

	postGateCheck(t, h, gateCheckReq{ContractID: "c1", Breaking: true})
	if !evaluator.calledResult.Breaking {
		t.Fatalf("Evaluate called with Breaking=%v, want true (must pass the request's hypothetical value through, not a hardcoded default)", evaluator.calledResult.Breaking)
	}
}

func TestHandleGateCheck_PassesRequestBreakingThrough_False(t *testing.T) {
	repo := &fakeGateCheckContractRepo{contracts: map[string]domain.Contract{"c1": {ID: "c1"}}}
	evaluator := &fakeGateEvaluator{result: appcontract.GateResult{Decision: appcontract.GateBlocked}}
	h := NewContractGateCheckHandlers(repo, evaluator)

	postGateCheck(t, h, gateCheckReq{ContractID: "c1", Breaking: false})
	if evaluator.calledResult.Breaking {
		t.Fatalf("Evaluate called with Breaking=%v, want false", evaluator.calledResult.Breaking)
	}
}

func TestHandleGateCheck_UnknownContract_Returns404(t *testing.T) {
	repo := &fakeGateCheckContractRepo{contracts: map[string]domain.Contract{}}
	evaluator := &fakeGateEvaluator{}
	h := NewContractGateCheckHandlers(repo, evaluator)

	w := postGateCheck(t, h, gateCheckReq{ContractID: "does-not-exist"})
	if w.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404, body = %s", w.Code, w.Body.String())
	}
}

func TestHandleGateCheck_MissingContractID_Returns400(t *testing.T) {
	h := NewContractGateCheckHandlers(&fakeGateCheckContractRepo{contracts: map[string]domain.Contract{}}, &fakeGateEvaluator{})

	w := postGateCheck(t, h, gateCheckReq{})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400, body = %s", w.Code, w.Body.String())
	}
}

func TestHandleGateCheck_EvaluateError_Returns500(t *testing.T) {
	repo := &fakeGateCheckContractRepo{contracts: map[string]domain.Contract{"c1": {ID: "c1"}}}
	evaluator := &fakeGateEvaluator{err: errors.New("boom: domain map unavailable")}
	h := NewContractGateCheckHandlers(repo, evaluator)

	w := postGateCheck(t, h, gateCheckReq{ContractID: "c1"})
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500, body = %s", w.Code, w.Body.String())
	}
}
