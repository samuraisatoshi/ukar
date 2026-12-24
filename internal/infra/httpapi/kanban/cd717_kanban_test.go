package kbhttp

// cd717_kanban_test.go — CD-717 errmap tests for kanban package (roadmap + swarm).

import (
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/roadmap"
	"github.com/samuraisatoshi/ukar/internal/domain/swarm"
)

func TestRoadmapErr_NotFoundSentinel_Returns404(t *testing.T) {
	got := roadmapErr(fmt.Errorf("wrap: %w", roadmap.ErrNotFound))
	if got != http.StatusNotFound {
		t.Fatalf("want 404, got %d", got)
	}
}

func TestRoadmapErr_GenericError_Returns500(t *testing.T) {
	got := roadmapErr(errors.New("db connection refused"))
	if got != http.StatusInternalServerError {
		t.Fatalf("want 500, got %d", got)
	}
}

func TestSwarmErrStatus_NotFound_Returns404(t *testing.T) {
	got := swarmErrStatus(fmt.Errorf("wrap: %w", swarm.ErrWorkerNotFound))
	if got != http.StatusNotFound {
		t.Fatalf("want 404, got %d", got)
	}
}

func TestSwarmErrStatus_AlreadyExists_Returns409(t *testing.T) {
	got := swarmErrStatus(fmt.Errorf("wrap: %w", swarm.ErrWorkerAlreadyExists))
	if got != http.StatusConflict {
		t.Fatalf("want 409, got %d", got)
	}
}

func TestSwarmErrStatus_GenericError_Returns500(t *testing.T) {
	got := swarmErrStatus(errors.New("io failure"))
	if got != http.StatusInternalServerError {
		t.Fatalf("want 500, got %d", got)
	}
}
