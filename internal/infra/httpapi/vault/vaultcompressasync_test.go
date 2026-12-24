package vaulthttp

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/app/vaultcompress"
	"github.com/samuraisatoshi/ukar/internal/app/vaultops"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	"github.com/samuraisatoshi/ukar/internal/domain/vault"
)

// --- minimal local fakes (package-scoped, mirrors vaultcompress's own test fakes) ---

type fakeAsyncDocs struct {
	docs  []vault.VaultDocument
	texts map[string]string
}

func (f fakeAsyncDocs) ListDocuments(vault.ListDocumentsCmd) ([]vault.VaultDocument, error) {
	return f.docs, nil
}
func (f fakeAsyncDocs) ReadRaw(cmd vault.ReadRawCmd) (string, error) { return f.texts[cmd.Path], nil }
func (f fakeAsyncDocs) WriteRaw(vault.WriteRawCmd) error             { return nil }

type fakeAsyncCards struct{ cards map[string]kanban.Card }

func (f fakeAsyncCards) GetCard(_ context.Context, id string) (kanban.Card, error) {
	c, ok := f.cards[id]
	if !ok {
		return kanban.Card{}, kanban.ErrNotFound
	}
	return c, nil
}

type fakeAsyncJudge struct{}

func (fakeAsyncJudge) Judge(context.Context, vaultops.NarrativeSection) (vaultcompress.JudgeVerdict, error) {
	return vaultcompress.JudgeVerdict{Action: "keep"}, nil
}

type fakeAsyncClock struct{}

func (fakeAsyncClock) Now() time.Time { return time.Now() }

type fakeAsyncBackup struct{}

func (fakeAsyncBackup) CommitBackup(context.Context, string, string) error { return nil }

const asyncFixtureDoc = "---\ncard: CD-1\n---\n\n## Critérios\n\n- [ ] Fazer X\n"

func newTestHandlers() *VaultCompressAsyncHandlers {
	docs := fakeAsyncDocs{
		docs:  []vault.VaultDocument{{Path: "scope/CD-1.md"}},
		texts: map[string]string{"scope/CD-1.md": asyncFixtureDoc},
	}
	cards := fakeAsyncCards{cards: map[string]kanban.Card{
		"CD-1": {ID: "CD-1", Title: "Teste", Criteria: []kanban.Criterion{{Description: "Fazer X"}}},
	}}
	jobs := vaultcompress.NewCompressJobManager(docs, cards, fakeAsyncJudge{}, fakeAsyncClock{})
	applier := vaultcompress.NewApplier(jobs, docs, docs, fakeAsyncBackup{})
	return NewVaultCompressAsyncHandlers(jobs, applier)
}

func doJSON(t *testing.T, mux *http.ServeMux, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	buf, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal request: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(buf))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func TestVaultCompressAsync_MissingFolder(t *testing.T) {
	mux := http.NewServeMux()
	newTestHandlers().Register(mux)

	rec := doJSON(t, mux, "/tools/vault.compress-async", map[string]string{})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}

func TestVaultCompressAsync_HappyPathAndStatus(t *testing.T) {
	mux := http.NewServeMux()
	newTestHandlers().Register(mux)

	rec := doJSON(t, mux, "/tools/vault.compress-async", map[string]string{"folder": "scope"})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	var started compressJobViewResp
	if err := json.Unmarshal(rec.Body.Bytes(), &started); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if started.JobID == "" {
		t.Fatal("expected a non-empty job_id")
	}

	deadline := time.Now().Add(2 * time.Second)
	var final compressJobViewResp
	for time.Now().Before(deadline) {
		rec = doJSON(t, mux, "/tools/vault.compress-async-status", map[string]string{"job_id": started.JobID})
		if rec.Code != http.StatusOK {
			t.Fatalf("status status = %d body=%s", rec.Code, rec.Body.String())
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &final); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if final.Status == "done" {
			break
		}
		time.Sleep(2 * time.Millisecond)
	}
	if final.Status != "done" {
		t.Fatal("job did not finish within deadline")
	}
	if len(final.Docs) != 1 || len(final.Docs[0].Items) != 1 {
		t.Fatalf("final.Docs = %+v, want 1 doc with 1 item", final.Docs)
	}
}

func TestVaultCompressAsyncStatus_NotFound(t *testing.T) {
	mux := http.NewServeMux()
	newTestHandlers().Register(mux)

	rec := doJSON(t, mux, "/tools/vault.compress-async-status", map[string]string{"job_id": "nope"})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}

func TestVaultCompressApply_ConfirmRequired(t *testing.T) {
	mux := http.NewServeMux()
	newTestHandlers().Register(mux)

	rec := doJSON(t, mux, "/tools/vault.compress-apply", map[string]any{"job_id": "whatever", "confirm": false})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422", rec.Code)
	}
}

func TestVaultCompressApply_JobNotFound(t *testing.T) {
	mux := http.NewServeMux()
	newTestHandlers().Register(mux)

	rec := doJSON(t, mux, "/tools/vault.compress-apply", map[string]any{"job_id": "nope", "confirm": true})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}

func TestVaultCompressApply_HappyPath(t *testing.T) {
	mux := http.NewServeMux()
	newTestHandlers().Register(mux)

	rec := doJSON(t, mux, "/tools/vault.compress-async", map[string]string{"folder": "scope"})
	var started compressJobViewResp
	_ = json.Unmarshal(rec.Body.Bytes(), &started)

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		rec = doJSON(t, mux, "/tools/vault.compress-async-status", map[string]string{"job_id": started.JobID})
		var v compressJobViewResp
		_ = json.Unmarshal(rec.Body.Bytes(), &v)
		if v.Status == "done" {
			break
		}
		time.Sleep(2 * time.Millisecond)
	}

	rec = doJSON(t, mux, "/tools/vault.compress-apply", map[string]any{"job_id": started.JobID, "confirm": true})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	var result applyJobResultResp
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(result.Docs) != 1 || !result.Docs[0].Applied {
		t.Fatalf("result.Docs = %+v, want 1 applied doc", result.Docs)
	}
}
