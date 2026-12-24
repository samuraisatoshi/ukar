// CD-CARD-ARTIFACT-LEDGER-T03: HTTP-level coverage.
package kbhttp

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	acapp "github.com/samuraisatoshi/ukar/internal/app/agentcontext"
	domain "github.com/samuraisatoshi/ukar/internal/domain/agentcontext"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

type alFakeArtifactRepo struct{ records map[string]domain.ArtifactRecord }

func newALFakeRepo() *alFakeArtifactRepo {
	return &alFakeArtifactRepo{records: map[string]domain.ArtifactRecord{}}
}
func (f *alFakeArtifactRepo) RecordArtifacts(_ context.Context, cardID, epicID string, filePaths []string, recordedAt time.Time) error {
	for _, fp := range filePaths {
		f.records[cardID+"|"+fp] = domain.ArtifactRecord{CardID: cardID, EpicID: epicID, FilePath: fp, RecordedAt: recordedAt}
	}
	return nil
}
func (f *alFakeArtifactRepo) ListByCard(_ context.Context, cardID string) ([]string, error) {
	var out []string
	for _, r := range f.records {
		if r.CardID == cardID {
			out = append(out, r.FilePath)
		}
	}
	return out, nil
}
func (f *alFakeArtifactRepo) ListByEpic(_ context.Context, epicID string) ([]string, error) {
	var out []string
	for _, r := range f.records {
		if r.EpicID == epicID {
			out = append(out, r.FilePath)
		}
	}
	return out, nil
}

func newArtifactLedgerTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	cards := &apFakeCards{cards: map[string]kanban.Card{"CD-1": {ID: "CD-1", EpicID: "EP-1"}}}
	repo := newALFakeRepo()
	svc := acapp.NewLedgerService(repo, cards, realClock{})
	h := NewArtifactLedgerHandlers(func(string) *acapp.LedgerService { return svc }, "WS-BOOT")
	mux := http.NewServeMux()
	h.Register(mux)
	return httptest.NewServer(mux)
}

func TestArtifactRecord_HappyPath(t *testing.T) {
	srv := newArtifactLedgerTestServer(t)
	defer srv.Close()

	resp, err := http.Post(srv.URL+"/tools/kanban.card-artifact-record", "application/json",
		bytes.NewBufferString(`{"card_id":"CD-1","file_paths":["a.go","b.go"]}`))
	if err != nil {
		t.Fatalf("post: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}
}

func TestArtifactRecord_MissingCardID(t *testing.T) {
	srv := newArtifactLedgerTestServer(t)
	defer srv.Close()

	resp, err := http.Post(srv.URL+"/tools/kanban.card-artifact-record", "application/json", bytes.NewBufferString(`{}`))
	if err != nil {
		t.Fatalf("post: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("want 400, got %d", resp.StatusCode)
	}
}

func TestArtifactListByCard_AfterRecord(t *testing.T) {
	srv := newArtifactLedgerTestServer(t)
	defer srv.Close()

	post := func(path, body string) *http.Response {
		resp, err := http.Post(srv.URL+path, "application/json", bytes.NewBufferString(body))
		if err != nil {
			t.Fatalf("post %s: %v", path, err)
		}
		return resp
	}
	post("/tools/kanban.card-artifact-record", `{"card_id":"CD-1","file_paths":["x.go","y.go"]}`).Body.Close()

	resp := post("/tools/kanban.card-artifact-list", `{"card_id":"CD-1"}`)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}
	var got []string
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("got %v, want 2 paths", got)
	}
}

func TestArtifactListByEpic_AfterRecord(t *testing.T) {
	srv := newArtifactLedgerTestServer(t)
	defer srv.Close()

	post := func(path, body string) *http.Response {
		resp, err := http.Post(srv.URL+path, "application/json", bytes.NewBufferString(body))
		if err != nil {
			t.Fatalf("post %s: %v", path, err)
		}
		return resp
	}
	post("/tools/kanban.card-artifact-record", `{"card_id":"CD-1","file_paths":["z.go"]}`).Body.Close()

	resp := post("/tools/kanban.epic-artifact-list", `{"epic_id":"EP-1"}`)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}
	var got []string
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(got) != 1 || got[0] != "z.go" {
		t.Fatalf("got %v, want [z.go]", got)
	}
}
