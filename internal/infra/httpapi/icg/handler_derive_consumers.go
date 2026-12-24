package icghttp

// handler_derive_consumers.go — CD-SHARED-RESOURCE-REGISTRY. POST
// /tools/icg.derive-consumers: popula o grafo de infra com o que os manifests
// de um env JÁ declaram (serviço usa secret / parâmetro), para que os checks
// de recurso compartilhado tenham sobre o que operar.
//
// Read-only em relação à cloud: lê manifests e registry, escreve só no grafo.
// Nenhum valor de secret é lido — só a referência.

import (
	"context"
	"net/http"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// ConsumerDeriver é a fatia que este handler consome (ISP).
type ConsumerDeriver interface {
	Derive(ctx context.Context, workspaceID, env string) (icgapp.DerivationReport, error)
}

// SetConsumerDerivation liga a derivação por workspace. Opcional: sem ela o
// endpoint responde 503 explícito, nunca um sucesso vazio.
func (h *ICGHandlers) SetConsumerDerivation(f func(workspace string) ConsumerDeriver) {
	h.deriveFactory = f
}

type deriveConsumersReq struct {
	Env         string `json:"env"`
	WorkspaceID string `json:"workspace_id,omitempty"`
}

func (h *ICGHandlers) handleDeriveConsumers(w http.ResponseWriter, r *http.Request) {
	var req deriveConsumersReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Env == "" {
		httputil.WriteError(w, http.StatusBadRequest, "env is required")
		return
	}
	if h.deriveFactory == nil {
		httputil.WriteError(w, http.StatusServiceUnavailable, "consumer derivation not configured")
		return
	}
	ws := resolveWorkspace(r, req.WorkspaceID, h.bootWS)

	report, err := h.deriveFactory(ws).Derive(r.Context(), ws, req.Env)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, report)
}
