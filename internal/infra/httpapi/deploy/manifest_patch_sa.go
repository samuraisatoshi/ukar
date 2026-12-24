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

// accountChangeAnswer is the answer of a set-sa or remove-sa call. It holds the
// masked manifest as stored after the call, the old and the new account list, and
// whether the audit entry was written (false when nothing changed).
type accountChangeAnswer struct {
	manifestDTO
	Change        deploy.AccountChange `json:"change"`
	AuditRecorded bool                 `json:"audit_recorded"`
}

// accountDryRunAnswer is the answer of a dry run: the two lists, no write.
type accountDryRunAnswer struct {
	DryRun bool                 `json:"dry_run"`
	OK     bool                 `json:"ok"`
	Change deploy.AccountChange `json:"change"`
}

// patchServiceAccount serves the ops set-sa and remove-sa of deploy.manifest-patch
// (CD-DEPLOY-MANIFEST-SET-SA). The use case loads the stored manifest and replaces
// only the account list, so the secret references stay as stored. A real call
// needs a wired audit trail: a change that cannot be recorded is not applied.
func (h *DeployHandlers) patchServiceAccount(w http.ResponseWriter, r *http.Request, req manifestPatchReq) {
	var v struct {
		ServiceAccount string `json:"service_account"`
	}
	if !patchDecodeValue(w, req.Value, &v) {
		return
	}
	if strings.TrimSpace(v.ServiceAccount) == "" {
		httputil.WriteError(w, http.StatusBadRequest, "value.service_account required for "+req.Op)
		return
	}
	if !req.DryRun && h.d.ManifestChanges == nil {
		httputil.WriteError(w, http.StatusServiceUnavailable,
			"the audit trail of manifest changes is not configured, so the tool changes no manifest")
		return
	}
	env := deploy.Env(req.Env)
	res, err := h.manifest(r).ChangeServiceAccount(r.Context(), req.Service, env, depapp.AccountOp(req.Op), v.ServiceAccount, req.DryRun)
	if err != nil {
		httputil.WriteError(w, accountChangeStatus(err), err.Error())
		return
	}
	if req.DryRun {
		httputil.WriteJSON(w, http.StatusOK, accountDryRunAnswer{DryRun: true, OK: true, Change: res.Change})
		return
	}
	answer := accountChangeAnswer{manifestDTO: toManifestDTO(maskManifestSecrets(res.Manifest)), Change: res.Change}
	if res.Change.Changed() {
		answer.AuditRecorded = h.recordAccountChange(r, req, res.Change, res.Manifest.WorkloadType)
	}
	httputil.WriteJSON(w, http.StatusOK, answer)
}

// recordAccountChange writes the audit entry of a change that was applied. A
// failure is logged at error level and never hidden: the change stays, and the
// answer says audit_recorded is false (the rule of the graph audit trail).
func (h *DeployHandlers) recordAccountChange(r *http.Request, req manifestPatchReq, ch deploy.AccountChange, workload deploy.WorkloadType) bool {
	_, scope := h.requestorAndScope(r)
	rec, err := depapp.AccountChangeRecord(scope, req.Service, deploy.Env(req.Env), depapp.AccountOp(req.Op), ch, r.Header.Get("X-Ukar-Session-ID"))
	if err == nil {
		rec.Workload = string(workload) // the adapter finds the entity of the manifest with it
		err = h.d.ManifestChanges.RecordManifestChange(r.Context(), rec)
	}
	if err != nil {
		slog.Error("deploy: manifest change audit failed", "op", req.Op, "service", req.Service, "env", req.Env, "err", err)
		return false
	}
	return true
}

// accountChangeStatus maps the errors of the account ops to an HTTP status: 400
// for a bad request, 422 for an account that is not in the list, and the usual
// mapping of deployErr for the rest (404, 403, 422).
func accountChangeStatus(err error) int {
	switch {
	case errors.Is(err, deploy.ErrEmptyServiceAccount), errors.Is(err, depapp.ErrUnknownAccountOp):
		return http.StatusBadRequest
	case errors.Is(err, deploy.ErrServiceAccountNotInManifest):
		return http.StatusUnprocessableEntity
	}
	return deployErr(err)
}
