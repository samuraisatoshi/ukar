package syshttp

import (
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	"net/http"
	"strings"

	domain "github.com/samuraisatoshi/ukar/internal/domain/bashanalyze"
	infra "github.com/samuraisatoshi/ukar/internal/infra/bashanalyze"
)

// BashAnalyzeHandlers exposes POST /tools/bash-analyze.
type BashAnalyzeHandlers struct {
	analyzer domain.AnalyzerPort
}

func NewBashAnalyzeHandlers() *BashAnalyzeHandlers {
	return &BashAnalyzeHandlers{analyzer: infra.NewStaticAnalyzer()}
}

func (h *BashAnalyzeHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/bash-analyze", h.handle)
}

type bashAnalyzeReq struct {
	ScriptPath string   `json:"script_path,omitempty"`
	Content    string   `json:"content"`
	Checks     []string `json:"checks,omitempty"`
}

func (h *BashAnalyzeHandlers) handle(w http.ResponseWriter, r *http.Request) {
	var req bashAnalyzeReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.Content) == "" {
		httputil.WriteError(w, http.StatusBadRequest, "content is required")
		return
	}

	result, err := h.analyzer.Analyze(&domain.BashAnalyzeInput{
		ScriptPath: req.ScriptPath,
		Content:    req.Content,
		Checks:     req.Checks,
	})
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	httputil.WriteJSON(w, http.StatusOK, result)
}
