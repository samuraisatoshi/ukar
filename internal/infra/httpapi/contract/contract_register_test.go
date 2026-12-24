package contracthttp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	appcontract "github.com/samuraisatoshi/ukar/internal/app/contract"
	domain "github.com/samuraisatoshi/ukar/internal/domain/contract"
)

// fakeFullContractRepo implements the whole domain.ContractRepository so
// RegistrationService/NotificationService can run for real against it.
type fakeFullContractRepo struct {
	current  map[string]domain.Contract
	versions map[string][]domain.ContractVersionEntry
}

func newFakeFullContractRepo() *fakeFullContractRepo {
	return &fakeFullContractRepo{current: map[string]domain.Contract{}, versions: map[string][]domain.ContractVersionEntry{}}
}

func (f *fakeFullContractRepo) Save(_ context.Context, c domain.Contract) error {
	f.current[c.ID] = c
	return nil
}

func (f *fakeFullContractRepo) SaveWithVersion(_ context.Context, c domain.Contract, e domain.ContractVersionEntry) error {
	for _, existing := range f.versions[c.ID] {
		if existing.Version == e.Version {
			if existing.ContentHash != e.ContentHash {
				return domain.ErrVersionHashMismatch
			}
			f.current[c.ID] = c
			return nil
		}
	}
	f.current[c.ID] = c
	f.versions[c.ID] = append(f.versions[c.ID], e)
	return nil
}

func (f *fakeFullContractRepo) Get(_ context.Context, id string) (domain.Contract, error) {
	c, ok := f.current[id]
	if !ok {
		return domain.Contract{}, domain.ErrNotFound
	}
	return c, nil
}

func (f *fakeFullContractRepo) ListByOwner(_ context.Context, owner string) ([]domain.Contract, error) {
	var out []domain.Contract
	for _, c := range f.current {
		if c.OwnerWorkspaceID == owner {
			out = append(out, c)
		}
	}
	return out, nil
}

func (f *fakeFullContractRepo) ListByType(_ context.Context, t domain.ContractType) ([]domain.Contract, error) {
	var out []domain.Contract
	for _, c := range f.current {
		if c.ContractType == t {
			out = append(out, c)
		}
	}
	return out, nil
}

func (f *fakeFullContractRepo) RecordVersion(_ context.Context, e domain.ContractVersionEntry) error {
	f.versions[e.ContractID] = append(f.versions[e.ContractID], e)
	return nil
}

func (f *fakeFullContractRepo) ListVersions(_ context.Context, id string) ([]domain.ContractVersionEntry, error) {
	return f.versions[id], nil
}

type fakeFullDependentsRepo struct {
	domain.ContractDependentRepository
	byContract map[string][]domain.ContractDependent
}

func (f *fakeFullDependentsRepo) ListByContract(_ context.Context, contractID string) ([]domain.ContractDependent, error) {
	return f.byContract[contractID], nil
}

type fakeHandlerNotifier struct {
	notified []string
}

func (f *fakeHandlerNotifier) Notify(_ context.Context, dependentWorkspaceID string, _ appcontract.NotificationPayload) error {
	f.notified = append(f.notified, dependentWorkspaceID)
	return nil
}

// fakeContractIndexer (CD-CONTRACT-F1) — captures reindex calls for assertion.
type fakeContractIndexer struct {
	err              error
	calledOwner      string
	calledContent    string
	calledContractID string
	calls            int
}

func (f *fakeContractIndexer) IndexContract(_ context.Context, ownerWorkspaceID, content string, c domain.Contract) error {
	f.calls++
	f.calledOwner = ownerWorkspaceID
	f.calledContent = content
	f.calledContractID = c.ID
	return f.err
}

func newTestContractHandlers(contracts *fakeFullContractRepo, deps *fakeFullDependentsRepo, notifier *fakeHandlerNotifier) *ContractHandlers {
	registration := appcontract.NewRegistrationService(contracts, func() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }, func(s string) string { return s })
	notification := appcontract.NewNotificationService(deps, notifier, nil)
	return NewContractHandlers(registration, notification, contracts)
}

func TestHandleRegister_NewContract_Idempotent(t *testing.T) {
	contracts := newFakeFullContractRepo()
	deps := &fakeFullDependentsRepo{byContract: map[string][]domain.ContractDependent{}}
	notifier := &fakeHandlerNotifier{}
	h := newTestContractHandlers(contracts, deps, notifier)

	reqBody := func() []byte {
		b, _ := json.Marshal(registerReq{
			OwnerWorkspaceID: "acme-api", OwnerDomain: "orders-api", ContractType: "rest-api", VaultPath: "contracts/api/v1/foo.md",
			Content: "same body",
		})
		return b
	}

	for i := 0; i < 2; i++ {
		req := httptest.NewRequest(http.MethodPost, "/tools/contract.register", bytes.NewReader(reqBody()))
		w := httptest.NewRecorder()
		h.handleRegister(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("iteration %d: status = %d, body = %s", i, w.Code, w.Body.String())
		}
	}
	versions, _ := contracts.ListVersions(context.Background(), "contracts/api/v1/foo.md")
	if len(versions) != 1 {
		t.Fatalf("versions = %d, want 1 (idempotent re-register)", len(versions))
	}
}

func TestHandleRegister_ChangeNotifiesDependents(t *testing.T) {
	contracts := newFakeFullContractRepo()
	deps := &fakeFullDependentsRepo{byContract: map[string][]domain.ContractDependent{
		"contracts/api/v1/foo.md": {{ContractID: "contracts/api/v1/foo.md", DependentWorkspaceID: "BACK-END"}},
	}}
	notifier := &fakeHandlerNotifier{}
	h := newTestContractHandlers(contracts, deps, notifier)

	body, _ := json.Marshal(registerReq{OwnerWorkspaceID: "acme-api", OwnerDomain: "orders-api", ContractType: "rest-api", VaultPath: "contracts/api/v1/foo.md", Content: "v1"})
	req := httptest.NewRequest(http.MethodPost, "/tools/contract.register", bytes.NewReader(body))
	w := httptest.NewRecorder()
	h.handleRegister(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", w.Code, w.Body.String())
	}
	var resp registerResp
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if !resp.Changed || resp.NotificationError != "" {
		t.Fatalf("unexpected response: %+v", resp)
	}
	if len(notifier.notified) != 1 || notifier.notified[0] != "BACK-END" {
		t.Fatalf("notified = %v, want [BACK-END]", notifier.notified)
	}
}

func TestHandleRegister_ChangeTriggersReindex(t *testing.T) {
	contracts := newFakeFullContractRepo()
	deps := &fakeFullDependentsRepo{byContract: map[string][]domain.ContractDependent{}}
	registration := appcontract.NewRegistrationService(contracts, func() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }, func(s string) string { return s })
	notification := appcontract.NewNotificationService(deps, &fakeHandlerNotifier{}, nil)
	indexer := &fakeContractIndexer{}
	h := NewContractHandlers(registration, notification, contracts).WithIndexer(indexer)

	body, _ := json.Marshal(registerReq{OwnerWorkspaceID: "acme-api", OwnerDomain: "orders-api", ContractType: "rest-api", VaultPath: "contracts/api/v1/foo.md", Content: "v1 content"})
	req := httptest.NewRequest(http.MethodPost, "/tools/contract.register", bytes.NewReader(body))
	w := httptest.NewRecorder()
	h.handleRegister(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", w.Code, w.Body.String())
	}
	if indexer.calls != 1 {
		t.Fatalf("indexer called %d times, want 1 (Changed=true must trigger reindex automatically)", indexer.calls)
	}
	if indexer.calledOwner != "acme-api" || indexer.calledContractID != "contracts/api/v1/foo.md" || indexer.calledContent != "v1 content" {
		t.Fatalf("indexer called with owner=%q contractID=%q content=%q, want acme-api/contracts/api/v1/foo.md/v1 content",
			indexer.calledOwner, indexer.calledContractID, indexer.calledContent)
	}
}

func TestHandleRegister_MetadataOnly_NoOp_DoesNotReindex(t *testing.T) {
	contracts := newFakeFullContractRepo()
	deps := &fakeFullDependentsRepo{byContract: map[string][]domain.ContractDependent{}}
	registration := appcontract.NewRegistrationService(contracts, func() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }, func(s string) string { return s })
	notification := appcontract.NewNotificationService(deps, &fakeHandlerNotifier{}, nil)
	indexer := &fakeContractIndexer{}
	h := NewContractHandlers(registration, notification, contracts).WithIndexer(indexer)

	reqBody := func() []byte {
		b, _ := json.Marshal(registerReq{OwnerWorkspaceID: "acme-api", OwnerDomain: "orders-api", ContractType: "rest-api", VaultPath: "c1", Content: "same body"})
		return b
	}
	for i := 0; i < 2; i++ {
		req := httptest.NewRequest(http.MethodPost, "/tools/contract.register", bytes.NewReader(reqBody()))
		h.handleRegister(httptest.NewRecorder(), req)
	}

	if indexer.calls != 1 {
		t.Fatalf("indexer called %d times, want 1 (no-op re-register on unchanged content must not reindex again)", indexer.calls)
	}
}

func TestHandleRegister_IndexerError_SurfacedNotFatal(t *testing.T) {
	contracts := newFakeFullContractRepo()
	deps := &fakeFullDependentsRepo{byContract: map[string][]domain.ContractDependent{}}
	registration := appcontract.NewRegistrationService(contracts, func() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }, func(s string) string { return s })
	notification := appcontract.NewNotificationService(deps, &fakeHandlerNotifier{}, nil)
	indexer := &fakeContractIndexer{err: errors.New("boom: embed backend unavailable")}
	h := NewContractHandlers(registration, notification, contracts).WithIndexer(indexer)

	body, _ := json.Marshal(registerReq{OwnerWorkspaceID: "acme-api", OwnerDomain: "orders-api", ContractType: "rest-api", VaultPath: "c1", Content: "v1"})
	req := httptest.NewRequest(http.MethodPost, "/tools/contract.register", bytes.NewReader(body))
	w := httptest.NewRecorder()
	h.handleRegister(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 — a reindex failure must not fail the whole register call, body = %s", w.Code, w.Body.String())
	}
	var resp registerResp
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if !resp.Changed {
		t.Fatal("Changed must still be true — the contract itself persisted successfully")
	}
	if resp.IndexError == "" {
		t.Fatal("IndexError must be surfaced, not silently swallowed")
	}
}

func TestHandleRegister_NilIndexer_Skipped(t *testing.T) {
	contracts := newFakeFullContractRepo()
	deps := &fakeFullDependentsRepo{byContract: map[string][]domain.ContractDependent{}}
	h := newTestContractHandlers(contracts, deps, &fakeHandlerNotifier{}) // no WithIndexer call

	body, _ := json.Marshal(registerReq{OwnerWorkspaceID: "acme-api", OwnerDomain: "orders-api", ContractType: "rest-api", VaultPath: "c1", Content: "v1"})
	req := httptest.NewRequest(http.MethodPost, "/tools/contract.register", bytes.NewReader(body))
	w := httptest.NewRecorder()
	h.handleRegister(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (nil indexer must be backward-compatible), body = %s", w.Code, w.Body.String())
	}
}

func TestHandleRegister_NonOwnerForbidden(t *testing.T) {
	contracts := newFakeFullContractRepo()
	deps := &fakeFullDependentsRepo{byContract: map[string][]domain.ContractDependent{}}
	h := newTestContractHandlers(contracts, deps, &fakeHandlerNotifier{})

	initial, _ := json.Marshal(registerReq{OwnerWorkspaceID: "acme-api", OwnerDomain: "orders-api", ContractType: "rest-api", VaultPath: "c1", Content: "v1"})
	req := httptest.NewRequest(http.MethodPost, "/tools/contract.register", bytes.NewReader(initial))
	h.handleRegister(httptest.NewRecorder(), req)

	hijack, _ := json.Marshal(registerReq{OwnerWorkspaceID: "OTHER", OwnerDomain: "other-domain", ContractType: "rest-api", VaultPath: "c1", Content: "v2", DeclaredBump: "patch"})
	req2 := httptest.NewRequest(http.MethodPost, "/tools/contract.register", bytes.NewReader(hijack))
	w2 := httptest.NewRecorder()
	h.handleRegister(w2, req2)

	if w2.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403, body = %s", w2.Code, w2.Body.String())
	}
}

func TestHandleGet_NotFound(t *testing.T) {
	contracts := newFakeFullContractRepo()
	h := newTestContractHandlers(contracts, &fakeFullDependentsRepo{}, &fakeHandlerNotifier{})

	body, _ := json.Marshal(getReq{ContractID: "does-not-exist"})
	req := httptest.NewRequest(http.MethodPost, "/tools/contract.get", bytes.NewReader(body))
	w := httptest.NewRecorder()
	h.handleGet(w, req)

	if w.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404, body = %s", w.Code, w.Body.String())
	}
}

func TestHandleList_ByOwner(t *testing.T) {
	contracts := newFakeFullContractRepo()
	now := time.Now()
	contracts.current["c1"] = domain.Contract{ID: "c1", OwnerWorkspaceID: "acme-api", OwnerDomain: "orders-api", ContractType: domain.ContractTypeRESTAPI, Version: domain.FirstSemVer, CreatedAt: now, UpdatedAt: now}
	contracts.current["c2"] = domain.Contract{ID: "c2", OwnerWorkspaceID: "OTHER", ContractType: domain.ContractTypeRESTAPI, Version: domain.FirstSemVer, CreatedAt: now, UpdatedAt: now}
	h := newTestContractHandlers(contracts, &fakeFullDependentsRepo{}, &fakeHandlerNotifier{})

	body, _ := json.Marshal(listReq{OwnerWorkspaceID: "acme-api"})
	req := httptest.NewRequest(http.MethodPost, "/tools/contract.list", bytes.NewReader(body))
	w := httptest.NewRecorder()
	h.handleList(w, req)

	var got []domain.Contract
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(got) != 1 || got[0].ID != "c1" {
		t.Fatalf("got %+v, want just c1", got)
	}
}

func TestHandleList_MissingFilterIsBadRequest(t *testing.T) {
	h := newTestContractHandlers(newFakeFullContractRepo(), &fakeFullDependentsRepo{}, &fakeHandlerNotifier{})

	body, _ := json.Marshal(listReq{})
	req := httptest.NewRequest(http.MethodPost, "/tools/contract.list", bytes.NewReader(body))
	w := httptest.NewRecorder()
	h.handleList(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", w.Code)
	}
}

func TestContractRegisterErr_MapsErrors(t *testing.T) {
	cases := []struct {
		err  error
		want int
	}{
		{domain.ErrNotContractOwner, http.StatusForbidden},
		{domain.ErrNotFound, http.StatusNotFound},
		{domain.ErrEmptyContent, http.StatusUnprocessableEntity},
		{errors.New("boom"), http.StatusInternalServerError},
	}
	for _, tc := range cases {
		if got := contractRegisterErr(tc.err); got != tc.want {
			t.Errorf("contractRegisterErr(%v) = %d, want %d", tc.err, got, tc.want)
		}
	}
}
