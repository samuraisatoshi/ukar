package deployhttp

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"

	depapp "github.com/samuraisatoshi/ukar/internal/app/deploy"
	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// The route deploy.manifest-retire (CD-DEPLOY-MANIFEST-RETIRE).
// Spec: 11-Domain-Reference/CD-DEPLOY-MANIFEST-RETIRE-spec.

type manifestRetireReq struct {
	Service string `json:"service"`
	Env     string `json:"env"`
	Reason  string `json:"reason"`
	DryRun  bool   `json:"dry_run"`
}

// manifestRetireAnswer is the answer of a retire. On a dry run the entity and the edges are the
// ones that a real call would remove, and archive_id is empty.
type manifestRetireAnswer struct {
	DryRun        bool     `json:"dry_run"`
	OK            bool     `json:"ok"`
	Service       string   `json:"service"`
	Env           string   `json:"env"`
	Reason        string   `json:"reason"`
	Steps         []string `json:"steps"`
	ArchiveID     string   `json:"archive_id,omitempty"`
	EntityID      string   `json:"entity_id"`
	EntityIDs     []string `json:"entity_ids"`
	EntityRemoved bool     `json:"entity_removed"`
	EdgeIDs       []string `json:"edge_ids"`
	AuditRecorded bool     `json:"audit_recorded"`
}

func (h *DeployHandlers) handleManifestRetire(w http.ResponseWriter, r *http.Request) {
	var req manifestRetireReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.Service) == "" || strings.TrimSpace(req.Env) == "" {
		httputil.WriteError(w, http.StatusBadRequest, "service and env are required")
		return
	}
	_, scope := h.requestorAndScope(r)
	res, err := h.manifest(r).Retire(r.Context(), depapp.RetireRequest{
		WorkspaceID: scope, Service: req.Service, Env: deploy.Env(req.Env), Reason: req.Reason,
		Actor: r.Header.Get("X-Ukar-Session-ID"), DryRun: req.DryRun,
	})
	if err != nil {
		status, msg := retireFailure(err)
		httputil.WriteError(w, status, msg)
		return
	}
	if res.AuditErr != nil {
		slog.Error("deploy: manifest retire audit failed", "service", res.Service, "env", res.Env, "archive_id", res.ArchiveID, "err", res.AuditErr)
	}
	httputil.WriteJSON(w, http.StatusOK, retireAnswer(res))
}

func retireAnswer(res depapp.RetireResult) manifestRetireAnswer {
	steps := make([]string, len(res.Steps))
	for i, s := range res.Steps {
		steps[i] = string(s)
	}
	edges, entities := res.EdgeIDs, res.EntityIDs
	if edges == nil {
		edges = []string{}
	}
	if entities == nil {
		entities = []string{}
	}
	return manifestRetireAnswer{
		DryRun: res.DryRun, OK: true, Service: res.Service, Env: string(res.Env), Reason: res.Reason, Steps: steps,
		ArchiveID: res.ArchiveID, EntityID: res.EntityID, EntityIDs: entities, EntityRemoved: res.EntityRemoved, EdgeIDs: edges,
		AuditRecorded: res.AuditRecorded,
	}
}

// retireStatus maps the errors of a retire to an HTTP status: 422 for a bad reason, 503 when a port
// is not wired, 409 when a step stopped the retire, and the usual mapping of deployErr for the rest.
// 409 and not 500: WriteError hides the text of a 5xx, and the caller needs the text (what is left).
func retireStatus(err error) int {
	var stopped *depapp.RetireError
	switch {
	case errors.Is(err, deploy.ErrRetireReasonRequired):
		return http.StatusUnprocessableEntity
	case errors.Is(err, depapp.ErrRetireNotConfigured):
		return http.StatusServiceUnavailable
	case errors.As(err, &stopped):
		return http.StatusConflict
	}
	return deployErr(err)
}

// retireFailure gives the status and the text for the caller. A stopped retire sends the safe text
// (the step, what is left, the ids) and logs the cause, which can hold details of the database.
func retireFailure(err error) (int, string) {
	var stopped *depapp.RetireError
	if errors.As(err, &stopped) {
		slog.Error("deploy: manifest retire stopped", "step", stopped.Step, "service", stopped.Service, "env", stopped.Env,
			"archive_id", stopped.ArchiveID, "entity_id", stopped.EntityID, "err", stopped.Err)
		return retireStatus(err), stopped.Safe()
	}
	return retireStatus(err), err.Error()
}
