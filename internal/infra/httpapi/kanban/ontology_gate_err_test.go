package kbhttp

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	kbapp "github.com/samuraisatoshi/ukar/internal/app/kanban"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

type ontologyBlockedMoveCardSvc struct {
	CardSvc
	moveErr error
}

func (s *ontologyBlockedMoveCardSvc) Move(_ context.Context, _ string, _ kanban.CardStatus) error {
	return s.moveErr
}

func TestKanbanErr_OntologyGateBlockedIs422AndCardMoveSurfacesDetail(t *testing.T) {
	blocker := fmt.Errorf("%w: onto-rules-enforced-and-verified: missing enforced_by/verified_by edge", kbapp.ErrOntologyGateBlocked)
	if got := kanbanErr(blocker); got != http.StatusUnprocessableEntity {
		t.Fatalf("kanbanErr(ErrOntologyGateBlocked) = %d, want 422", got)
	}

	h := NewKanbanHandlers(KanbanDeps{
		Card: &ontologyBlockedMoveCardSvc{moveErr: blocker},
	})
	mux := http.NewServeMux()
	h.Register(mux)

	req := httptest.NewRequest(http.MethodPost, "/tools/kanban.card-move", bytes.NewBufferString(`{"id":"CD-135","to":"review"}`))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("POST /tools/kanban.card-move status = %d, want 422; body=%s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), `"internal error"`) {
		t.Fatalf("body must not mask 422 as internal error: %s", rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "onto-rules-enforced-and-verified") {
		t.Fatalf("body missing actionable blocker detail: %s", rec.Body.String())
	}
}
