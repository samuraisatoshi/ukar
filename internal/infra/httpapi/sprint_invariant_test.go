// CD-SPRINT-INVARIANTS (EP-AGENT-PROFILE-HIERARCHY): HTTP-level coverage for
// kanban.sprint-invariant-add/remove.
package httpapi_test

import (
	"net/http"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

func TestSprintInvariantAdd_HappyPath(t *testing.T) {
	srv := newServer(fakeCardReader{}, fakeCardSvc{}, fakeSprintSvc{}, fakeEpicSvc{}, fakeGovSvc{}, fakeBoardSvc{})
	defer srv.Close()

	resp := post(t, srv.URL+"/tools/kanban.sprint-invariant-add", `{"sprint_id":"SP-1","invariant":"generalize across CPG segments"}`)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}
}

func TestSprintInvariantAdd_MissingSprintID(t *testing.T) {
	srv := newServer(fakeCardReader{}, fakeCardSvc{}, fakeSprintSvc{}, fakeEpicSvc{}, fakeGovSvc{}, fakeBoardSvc{})
	defer srv.Close()

	resp := post(t, srv.URL+"/tools/kanban.sprint-invariant-add", `{"invariant":"x"}`)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("want 400, got %d", resp.StatusCode)
	}
}

func TestSprintInvariantAdd_EmptyInvariant_Returns400(t *testing.T) {
	srv := newServer(fakeCardReader{}, fakeCardSvc{}, fakeSprintSvc{err: kanban.ErrEmptyInvariant}, fakeEpicSvc{}, fakeGovSvc{}, fakeBoardSvc{})
	defer srv.Close()

	resp := post(t, srv.URL+"/tools/kanban.sprint-invariant-add", `{"sprint_id":"SP-1","invariant":""}`)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("want 400 (ErrEmptyInvariant), got %d", resp.StatusCode)
	}
}

func TestSprintInvariantRemove_HappyPath(t *testing.T) {
	srv := newServer(fakeCardReader{}, fakeCardSvc{}, fakeSprintSvc{}, fakeEpicSvc{}, fakeGovSvc{}, fakeBoardSvc{})
	defer srv.Close()

	resp := post(t, srv.URL+"/tools/kanban.sprint-invariant-remove", `{"sprint_id":"SP-1","invariant":"x"}`)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}
}
