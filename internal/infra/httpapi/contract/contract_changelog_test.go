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

type fakeChangelogContractRepo struct {
	domain.ContractRepository
	contracts map[string]domain.Contract
	versions  map[string][]domain.ContractVersionEntry
}

func (f *fakeChangelogContractRepo) Get(_ context.Context, id string) (domain.Contract, error) {
	c, ok := f.contracts[id]
	if !ok {
		return domain.Contract{}, domain.ErrNotFound
	}
	return c, nil
}

func (f *fakeChangelogContractRepo) ListVersions(_ context.Context, contractID string) ([]domain.ContractVersionEntry, error) {
	return f.versions[contractID], nil
}

func TestHandleChangelog_ReturnsAllVersionsWithBreakingFlag(t *testing.T) {
	now := time.Now()
	repo := &fakeChangelogContractRepo{
		contracts: map[string]domain.Contract{"c1": {ID: "c1"}},
		versions: map[string][]domain.ContractVersionEntry{
			"c1": {
				{ContractID: "c1", Version: domain.FirstSemVer, ContentHash: "h1", Breaking: false, Notes: "initial registration", CreatedAt: now},
				{ContractID: "c1", Version: domain.SemVer{Major: 2}, ContentHash: "h2", Breaking: true, Notes: "breaking change", CreatedAt: now.Add(time.Hour)},
			},
		},
	}
	h := NewContractChangelogHandlers(repo)

	body, _ := json.Marshal(changelogReq{ContractID: "c1"})
	req := httptest.NewRequest(http.MethodPost, "/tools/contract.changelog", bytes.NewReader(body))
	w := httptest.NewRecorder()

	h.handleChangelog(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", w.Code, w.Body.String())
	}
	var got []changelogEntry
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d entries, want 2", len(got))
	}
	if got[0].Breaking || !got[1].Breaking {
		t.Fatalf("breaking flags = %+v, want [false, true]", got)
	}
	if got[0].Version != "1.0.0" || got[1].Version != "2.0.0" {
		t.Fatalf("versions = [%s, %s], want [1.0.0, 2.0.0]", got[0].Version, got[1].Version)
	}
}

func TestHandleChangelog_SingleVersionForNeverChangedContract(t *testing.T) {
	now := time.Now()
	repo := &fakeChangelogContractRepo{
		contracts: map[string]domain.Contract{"c1": {ID: "c1"}},
		versions: map[string][]domain.ContractVersionEntry{
			"c1": {{ContractID: "c1", Version: domain.FirstSemVer, ContentHash: "h1", Notes: "initial registration", CreatedAt: now}},
		},
	}
	h := NewContractChangelogHandlers(repo)

	body, _ := json.Marshal(changelogReq{ContractID: "c1"})
	req := httptest.NewRequest(http.MethodPost, "/tools/contract.changelog", bytes.NewReader(body))
	w := httptest.NewRecorder()

	h.handleChangelog(w, req)

	var got []changelogEntry
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("got %d entries, want 1 (never-changed contract still has its initial registration entry)", len(got))
	}
}

func TestHandleChangelog_UnknownContractReturns404(t *testing.T) {
	repo := &fakeChangelogContractRepo{contracts: map[string]domain.Contract{}, versions: map[string][]domain.ContractVersionEntry{}}
	h := NewContractChangelogHandlers(repo)

	body, _ := json.Marshal(changelogReq{ContractID: "does-not-exist"})
	req := httptest.NewRequest(http.MethodPost, "/tools/contract.changelog", bytes.NewReader(body))
	w := httptest.NewRecorder()

	h.handleChangelog(w, req)

	if w.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404, body = %s", w.Code, w.Body.String())
	}
}
