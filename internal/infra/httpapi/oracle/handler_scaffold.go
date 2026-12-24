// Package oracle — handler_scaffold.go
// HTTP handler for oracle.scaffold (CD-1063): creates a new oracle guide file
// from a domain-specific template, guaranteed compliant with oracle.audit.
package oracle

import (
	"errors"
	"net/http"

	oracleapp "github.com/samuraisatoshi/ukar/internal/app/oracle"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// OracleScaffoldHandlers wires oracle.scaffold into the HTTP mux.
type OracleScaffoldHandlers struct {
	svc *oracleapp.ScaffoldService
}

// NewOracleScaffoldHandlers returns handlers backed by a ScaffoldService.
// Pass an empty string to use the default path resolution.
func NewOracleScaffoldHandlers(guidesDir string) *OracleScaffoldHandlers {
	return &OracleScaffoldHandlers{svc: oracleapp.NewScaffoldService(guidesDir)}
}

// Register attaches oracle.scaffold to mux.
func (h *OracleScaffoldHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/oracle.scaffold", h.handleScaffold)
}

func (h *OracleScaffoldHandlers) handleScaffold(w http.ResponseWriter, r *http.Request) {
	var req oracleapp.ScaffoldRequest
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Name == "" {
		httputil.WriteError(w, http.StatusBadRequest, "name is required")
		return
	}

	result, err := h.svc.Scaffold(req)
	if err != nil {
		if errors.Is(err, oracleapp.ErrAlreadyExists) {
			httputil.WriteError(w, http.StatusConflict, "guide already exists: "+req.Name+".md")
			return
		}
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusCreated, result)
}
