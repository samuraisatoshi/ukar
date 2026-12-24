package contracthttp

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	domain "github.com/samuraisatoshi/ukar/internal/domain/contract"
)

type fakeContractRepo struct {
	domain.ContractRepository
	contracts map[string]domain.Contract
}

func (f *fakeContractRepo) Get(_ context.Context, id string) (domain.Contract, error) {
	c, ok := f.contracts[id]
	if !ok {
		return domain.Contract{}, domain.ErrNotFound
	}
	return c, nil
}

type fakeDependentRepo struct {
	domain.ContractDependentRepository
	added   []domain.ContractDependent
	removed []string
}

func (f *fakeDependentRepo) Add(_ context.Context, d domain.ContractDependent) error {
	for _, existing := range f.added {
		if existing.ContractID == d.ContractID && existing.DependentWorkspaceID == d.DependentWorkspaceID && existing.DependentDomain == d.DependentDomain {
			return nil // idempotent
		}
	}
	f.added = append(f.added, d)
	return nil
}

func (f *fakeDependentRepo) Remove(_ context.Context, contractID, dependentWorkspaceID, dependentDomain string) error {
	f.removed = append(f.removed, contractID+"|"+dependentWorkspaceID+"|"+dependentDomain)
	return nil
}

func (f *fakeDependentRepo) ListByContract(_ context.Context, contractID string) ([]domain.ContractDependent, error) {
	var out []domain.ContractDependent
	for _, d := range f.added {
		if d.ContractID == contractID {
			out = append(out, d)
		}
	}
	return out, nil
}

type fakeAuthorizer struct{ allow map[string]bool }

func (f fakeAuthorizer) IsAuthorized(_ context.Context, requestor, target string) (bool, error) {
	return f.allow[requestor+"->"+target], nil
}

func testContract(id, owner string) domain.Contract {
	return domain.Contract{ID: id, ContractType: domain.ContractTypeRESTAPI, OwnerWorkspaceID: owner, OwnerDomain: "owner-domain", Version: domain.FirstSemVer, Status: domain.StatusDraft, ContentHash: "h1", VaultPath: id, CreatedAt: time.Now(), UpdatedAt: time.Now()}
}

func TestHandleSubscribe_DefaultsToActor(t *testing.T) {
	contracts := &fakeContractRepo{contracts: map[string]domain.Contract{"c1": testContract("c1", "acme-api")}}
	deps := &fakeDependentRepo{}
	h := NewContractDependentHandlers(deps, contracts, "BACK-END")

	body, _ := json.Marshal(subscribeReq{ContractID: "c1", DependentDomain: "consumer-domain"})
	req := httptest.NewRequest(http.MethodPost, "/tools/contract.subscribe", bytes.NewReader(body))
	req.Header.Set("X-Ukar-Workspace", "BACK-END")
	w := httptest.NewRecorder()

	h.handleSubscribe(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", w.Code, w.Body.String())
	}
	if len(deps.added) != 1 || deps.added[0].DependentWorkspaceID != "BACK-END" {
		t.Fatalf("unexpected added: %+v", deps.added)
	}
}

func TestHandleSubscribe_MissingDependentDomainRejected(t *testing.T) {
	contracts := &fakeContractRepo{contracts: map[string]domain.Contract{"c1": testContract("c1", "acme-api")}}
	deps := &fakeDependentRepo{}
	h := NewContractDependentHandlers(deps, contracts, "BACK-END")

	body, _ := json.Marshal(subscribeReq{ContractID: "c1"})
	req := httptest.NewRequest(http.MethodPost, "/tools/contract.subscribe", bytes.NewReader(body))
	req.Header.Set("X-Ukar-Workspace", "BACK-END")
	w := httptest.NewRecorder()

	h.handleSubscribe(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400, body = %s", w.Code, w.Body.String())
	}
	if len(deps.added) != 0 {
		t.Fatalf("expected no subscription added, got %+v", deps.added)
	}
}

func TestHandleSubscribe_Idempotent(t *testing.T) {
	contracts := &fakeContractRepo{contracts: map[string]domain.Contract{"c1": testContract("c1", "acme-api")}}
	deps := &fakeDependentRepo{}
	h := NewContractDependentHandlers(deps, contracts, "BACK-END")

	for i := 0; i < 2; i++ {
		body, _ := json.Marshal(subscribeReq{ContractID: "c1", DependentDomain: "consumer-domain"})
		req := httptest.NewRequest(http.MethodPost, "/tools/contract.subscribe", bytes.NewReader(body))
		req.Header.Set("X-Ukar-Workspace", "BACK-END")
		w := httptest.NewRecorder()
		h.handleSubscribe(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("iteration %d: status = %d, body = %s", i, w.Code, w.Body.String())
		}
	}
	if len(deps.added) != 1 {
		t.Fatalf("added = %d, want 1 (idempotent)", len(deps.added))
	}
}

func TestHandleSubscribe_CrossWorkspaceRequiresAuthorization(t *testing.T) {
	contracts := &fakeContractRepo{contracts: map[string]domain.Contract{"c1": testContract("c1", "acme-api")}}
	deps := &fakeDependentRepo{}
	h := NewContractDependentHandlers(deps, contracts, "acme-api").
		WithAuthorizer(fakeAuthorizer{allow: map[string]bool{"acme-api->BACK-END": true}})

	body, _ := json.Marshal(subscribeReq{ContractID: "c1", DependentWorkspaceID: "BACK-END", DependentDomain: "consumer-domain"})
	req := httptest.NewRequest(http.MethodPost, "/tools/contract.subscribe", bytes.NewReader(body))
	req.Header.Set("X-Ukar-Workspace", "acme-api")
	w := httptest.NewRecorder()

	h.handleSubscribe(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", w.Code, w.Body.String())
	}
	if len(deps.added) != 1 || deps.added[0].DependentWorkspaceID != "BACK-END" {
		t.Fatalf("unexpected added: %+v", deps.added)
	}
}

func TestHandleSubscribe_UnauthorizedCrossWorkspaceForbidden(t *testing.T) {
	contracts := &fakeContractRepo{contracts: map[string]domain.Contract{"c1": testContract("c1", "acme-api")}}
	deps := &fakeDependentRepo{}
	h := NewContractDependentHandlers(deps, contracts, "acme-api").
		WithAuthorizer(fakeAuthorizer{allow: map[string]bool{}})

	body, _ := json.Marshal(subscribeReq{ContractID: "c1", DependentWorkspaceID: "OTHER-GROUP", DependentDomain: "consumer-domain"})
	req := httptest.NewRequest(http.MethodPost, "/tools/contract.subscribe", bytes.NewReader(body))
	req.Header.Set("X-Ukar-Workspace", "acme-api")
	w := httptest.NewRecorder()

	h.handleSubscribe(w, req)

	if w.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403, body = %s", w.Code, w.Body.String())
	}
	if len(deps.added) != 0 {
		t.Fatalf("expected no subscription added, got %+v", deps.added)
	}
}

func TestHandleSubscribe_UnresolvableActorFailsClosed(t *testing.T) {
	contracts := &fakeContractRepo{contracts: map[string]domain.Contract{"c1": testContract("c1", "acme-api")}}
	deps := &fakeDependentRepo{}
	h := NewContractDependentHandlers(deps, contracts, "" /* no boot default */).
		WithAuthorizer(fakeAuthorizer{allow: map[string]bool{"->BACK-END": true}})

	body, _ := json.Marshal(subscribeReq{ContractID: "c1", DependentWorkspaceID: "BACK-END", DependentDomain: "consumer-domain"})
	req := httptest.NewRequest(http.MethodPost, "/tools/contract.subscribe", bytes.NewReader(body))
	w := httptest.NewRecorder()

	h.handleSubscribe(w, req)

	if w.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403 (fail-closed), body = %s", w.Code, w.Body.String())
	}
}

func TestHandleDependentsList(t *testing.T) {
	deps := &fakeDependentRepo{added: []domain.ContractDependent{
		{ContractID: "c1", DependentWorkspaceID: "BACK-END", RegisteredAt: time.Now()},
		{ContractID: "c1", DependentWorkspaceID: "CLIENT-PORTAL", RegisteredAt: time.Now()},
	}}
	h := NewContractDependentHandlers(deps, &fakeContractRepo{}, "acme-api")

	body, _ := json.Marshal(dependentsListReq{ContractID: "c1"})
	req := httptest.NewRequest(http.MethodPost, "/tools/contract.dependents-list", bytes.NewReader(body))
	w := httptest.NewRecorder()

	h.handleDependentsList(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", w.Code, w.Body.String())
	}
	var got []domain.ContractDependent
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d dependents, want 2", len(got))
	}
}

func TestHandleUnsubscribe(t *testing.T) {
	deps := &fakeDependentRepo{}
	h := NewContractDependentHandlers(deps, &fakeContractRepo{}, "BACK-END")

	body, _ := json.Marshal(unsubscribeReq{ContractID: "c1", DependentDomain: "consumer-domain"})
	req := httptest.NewRequest(http.MethodPost, "/tools/contract.unsubscribe", bytes.NewReader(body))
	req.Header.Set("X-Ukar-Workspace", "BACK-END")
	w := httptest.NewRecorder()

	h.handleUnsubscribe(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", w.Code, w.Body.String())
	}
	if len(deps.removed) != 1 || deps.removed[0] != "c1|BACK-END|consumer-domain" {
		t.Fatalf("unexpected removed: %+v", deps.removed)
	}
}

func TestHandleUnsubscribe_MissingDependentDomainRejected(t *testing.T) {
	deps := &fakeDependentRepo{}
	h := NewContractDependentHandlers(deps, &fakeContractRepo{}, "BACK-END")

	body, _ := json.Marshal(unsubscribeReq{ContractID: "c1"})
	req := httptest.NewRequest(http.MethodPost, "/tools/contract.unsubscribe", bytes.NewReader(body))
	req.Header.Set("X-Ukar-Workspace", "BACK-END")
	w := httptest.NewRecorder()

	h.handleUnsubscribe(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400, body = %s", w.Code, w.Body.String())
	}
	if len(deps.removed) != 0 {
		t.Fatalf("expected no removal, got %+v", deps.removed)
	}
}
