// Package httpapi_test — snake_case serialisation tests for kanban domain (CD-712).
package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// ── Sprint ────────────────────────────────────────────────────────────────────

func TestSprintCasingSnakeCase(t *testing.T) {
	s := kanban.Sprint{
		ID:              "SP-001",
		Name:            "Sprint 1",
		Goal:            "ship feature",
		Status:          kanban.SprintPlanning,
		VelocityPlanned: 20,
		VelocityActual:  0,
		CreatedAt:       time.Now(),
	}
	m := mustMarshal(t, s)

	assertKey(t, m, "id")
	assertKey(t, m, "name")
	assertKey(t, m, "goal")
	assertKey(t, m, "status")
	assertKey(t, m, "velocity_planned")
	assertKey(t, m, "velocity_actual")
	assertKey(t, m, "created_at")
	assertKey(t, m, "started_at")
	assertKey(t, m, "closed_at")

	refuseKey(t, m, "ID")
	refuseKey(t, m, "Name")
	refuseKey(t, m, "Status")
	refuseKey(t, m, "VelocityPlanned")
	refuseKey(t, m, "VelocityActual")
	refuseKey(t, m, "CreatedAt")
}

// ── Epic ──────────────────────────────────────────────────────────────────────

func TestEpicCasingSnakeCase(t *testing.T) {
	e := kanban.Epic{
		ID:          "EP-001",
		Title:       "Big Feature",
		Description: "some desc",
		Status:      kanban.EpicBacklog,
		Priority:    kanban.PriorityHigh,
		ReleaseTag:  "v1.0",
		CreatedAt:   time.Now(),
		Metadata:    map[string]string{"foo": "bar"},
	}
	m := mustMarshal(t, e)

	assertKey(t, m, "id")
	assertKey(t, m, "title")
	assertKey(t, m, "description")
	assertKey(t, m, "status")
	assertKey(t, m, "priority")
	assertKey(t, m, "release_tag")
	assertKey(t, m, "created_at")
	assertKey(t, m, "started_at")
	assertKey(t, m, "approved_at")
	assertKey(t, m, "metadata")

	refuseKey(t, m, "ID")
	refuseKey(t, m, "Title")
	refuseKey(t, m, "Status")
	refuseKey(t, m, "ReleaseTag")
	refuseKey(t, m, "CreatedAt")
	refuseKey(t, m, "Metadata")
}

// ── HTTP endpoint integration: sprint-get and epic-get ────────────────────────

func TestSprintGetHTTPCasing(t *testing.T) {
	wantSprint := kanban.Sprint{
		ID:              "SP-999",
		Name:            "Sprint 999",
		Goal:            "deliver",
		Status:          kanban.SprintActive,
		VelocityPlanned: 30,
		VelocityActual:  10,
		CreatedAt:       time.Now(),
	}

	sprintRepo := &staticSprintRepo{sprint: wantSprint}
	srv := newServer(fakeCardReader{}, fakeCardSvc{}, &fakeSprintSvcGet{sprint: wantSprint}, fakeEpicSvc{}, fakeGovSvc{}, fakeBoardSvc{})
	defer srv.Close()

	resp := post(t, srv.URL+"/tools/kanban.sprint-get", `{"id":"SP-999"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}
	_ = sprintRepo

	var body map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	resp.Body.Close()

	assertKey(t, body, "velocity_planned")
	assertKey(t, body, "velocity_actual")
	assertKey(t, body, "created_at")
	refuseKey(t, body, "VelocityPlanned")
	refuseKey(t, body, "VelocityActual")
	refuseKey(t, body, "CreatedAt")
}

func TestEpicGetHTTPCasing(t *testing.T) {
	wantEpic := kanban.Epic{
		ID:       "EP-999",
		Title:    "Epic 999",
		Status:   kanban.EpicBacklog,
		Priority: kanban.PriorityMedium,
		Metadata: map[string]string{},
	}

	srv := newServer(fakeCardReader{}, fakeCardSvc{}, fakeSprintSvc{}, &fakeEpicSvcGet{epic: wantEpic}, fakeGovSvc{}, fakeBoardSvc{})
	defer srv.Close()

	resp := post(t, srv.URL+"/tools/kanban.epic-get", `{"id":"EP-999"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}

	var body map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	resp.Body.Close()

	assertKey(t, body, "id")
	assertKey(t, body, "title")
	assertKey(t, body, "status")
	assertKey(t, body, "priority")
	assertKey(t, body, "release_tag")
	assertKey(t, body, "created_at")
	assertKey(t, body, "started_at")
	assertKey(t, body, "approved_at")
	refuseKey(t, body, "ID")
	refuseKey(t, body, "Title")
	refuseKey(t, body, "Status")
	refuseKey(t, body, "ReleaseTag")
	refuseKey(t, body, "CreatedAt")
}

// ── fakes for sprint-get / epic-get HTTP tests ────────────────────────────────

type fakeSprintSvcGet struct {
	fakeSprintSvc
	sprint kanban.Sprint
}

func (f *fakeSprintSvcGet) Get(_ context.Context, _ string) (kanban.Sprint, error) {
	return f.sprint, nil
}

type fakeEpicSvcGet struct {
	fakeEpicSvc
	epic kanban.Epic
}

func (f *fakeEpicSvcGet) Get(_ context.Context, _ string) (kanban.Epic, error) {
	return f.epic, nil
}

// staticSprintRepo is used as a compile-time check only; not wired into the
// server (the sprintSvc fake handles Get directly).
type staticSprintRepo struct {
	sprint kanban.Sprint
}

func (r *staticSprintRepo) GetSprint(_ context.Context, _ string) (kanban.Sprint, error) {
	return r.sprint, nil
}
func (r *staticSprintRepo) ListSprints(_ context.Context) ([]kanban.Sprint, error) {
	return []kanban.Sprint{r.sprint}, nil
}
func (r *staticSprintRepo) ListSprintsFiltered(_ context.Context, _ kanban.SprintStatus, _ string, _, _ int) ([]kanban.Sprint, int, error) {
	return []kanban.Sprint{r.sprint}, 1, nil
}
func (r *staticSprintRepo) SaveSprint(_ context.Context, _ kanban.Sprint) error { return nil }
