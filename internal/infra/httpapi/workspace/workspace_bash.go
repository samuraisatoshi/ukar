package wshttp

import (
	"net/http"

	appworkspace "github.com/samuraisatoshi/ukar/internal/app/workspace"
	"github.com/samuraisatoshi/ukar/internal/domain/inference"
	domainpty "github.com/samuraisatoshi/ukar/internal/domain/pty"
	domainws "github.com/samuraisatoshi/ukar/internal/domain/workspace"
	infrainference "github.com/samuraisatoshi/ukar/internal/infra/inference"
	infrapty "github.com/samuraisatoshi/ukar/internal/infra/pty"
)

// WorkspaceBashHandlers exposes POST /tools/workspace-bash.
type WorkspaceBashHandlers struct {
	useCases *appworkspace.WorkspaceBashUseCases
	kb       KBAdvisoryPort
}

// SetKBAdvisory wires the KB advisory port (optional; nil = feature disabled).
func (h *WorkspaceBashHandlers) SetKBAdvisory(port KBAdvisoryPort) {
	h.kb = port
}

// SetOpObserver wires the (optional) runbook op observer onto the bash use case
// (nil disables runbook op capture — see runbookforgeapp.CandidateDetectionService).
func (h *WorkspaceBashHandlers) SetOpObserver(o appworkspace.OpObserver) {
	h.useCases.SetOpObserver(o)
}

// NewWorkspaceBashHandlers wires WorkspaceBashUseCases with the PTY runner.
// A completer for analyze=true requests is available when OLLAMA_URL is set
// or the claude CLI (headless) is on PATH; otherwise nil, preserving the
// original "feature disabled" behavior (CD-INSTALLER-LOW-RESOURCE-HOST-ADVISORY).
func NewWorkspaceBashHandlers(wsRepo domainws.WorkspaceRepository, publish domainpty.BrokerPublishFn) *WorkspaceBashHandlers {
	runner := infrapty.NewWorkspacePtyRunner()
	var inf inference.LocalInference = infrainference.SelectCompleterOr(nil)
	uc := appworkspace.NewWorkspaceBashUseCases(runner, wsRepo, publish, inf)
	return &WorkspaceBashHandlers{useCases: uc}
}

// NewWorkspaceBashHandlersWithUC allows injecting a pre-built use case (for testing).
func NewWorkspaceBashHandlersWithUC(uc *appworkspace.WorkspaceBashUseCases) *WorkspaceBashHandlers {
	return &WorkspaceBashHandlers{useCases: uc}
}

func (h *WorkspaceBashHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/workspace-bash", h.handle)
}

// ── DTOs ─────────────────────────────────────────────────────────────────────

type workspaceBashReq struct {
	WorkspaceID    *string `json:"workspace_id,omitempty"`
	Mode           string  `json:"mode,omitempty"`
	Command        *string `json:"command,omitempty"`
	Prompt         *string `json:"prompt,omitempty"`
	Env            *string `json:"env,omitempty"`
	Workdir        *string `json:"workdir,omitempty"`
	TimeoutMs      int64   `json:"timeout_ms,omitempty"`
	AutoConfirm    bool    `json:"auto_confirm,omitempty"`
	StreamToBroker *bool   `json:"stream_to_broker,omitempty"`
	// Analyze triggers llama3.2 summarisation (opt-in). Output <= 8 KB only.
	Analyze bool    `json:"analyze,omitempty"`
	AgentID *string `json:"agent_id,omitempty"`
}

type workspaceBashResp struct {
	ExitCode     int    `json:"exitCode"`
	OutputSha256 string `json:"outputSha256"`
	DurationMs   int64  `json:"durationMs"`
	FilePath     string `json:"filePath"`
	Lines        int    `json:"lines"`
	SizeBytes    int64  `json:"sizeBytes"`
	// DiagnosticExcerpt is populated on non-zero exit codes.
	DiagnosticExcerpt *string `json:"diagnostic,omitempty"`
	// Analysis is populated when analyze=true and output <= 8 KB.
	Analysis *string `json:"analysis,omitempty"`
	// Truncated is set when analyze=true but output > 8 KB — analysis was skipped.
	Truncated *string `json:"truncated,omitempty"`
	// KBAdvisory is populated pre-execution when the command matches operational
	// keywords and the KB contains relevant entries above the score threshold.
	KBAdvisory *string `json:"kb_advisory,omitempty"`
}

// ── Handler ───────────────────────────────────────────────────────────────────

func (h *WorkspaceBashHandlers) handle(w http.ResponseWriter, r *http.Request) {
	var req workspaceBashReq
	if !decodeJSON(w, r, &req) {
		return
	}

	mode := domainpty.ModeShell
	if req.Mode == string(domainpty.ModeClaudeCode) {
		mode = domainpty.ModeClaudeCode
	}

	streamToBroker := true
	if req.StreamToBroker != nil {
		streamToBroker = *req.StreamToBroker
	}

	input := &domainpty.WorkspaceBashInput{
		Mode:           mode,
		Command:        req.Command,
		Prompt:         req.Prompt,
		Env:            req.Env,
		Workdir:        req.Workdir,
		TimeoutMs:      req.TimeoutMs,
		AutoConfirm:    req.AutoConfirm,
		StreamToBroker: streamToBroker,
		Analyze:        req.Analyze,
		AgentID:        req.AgentID,
	}

	var advisory *string
	if h.kb != nil && req.WorkspaceID != nil && req.Command != nil {
		if s := buildKBAdvisory(r.Context(), h.kb, *req.WorkspaceID, *req.Command); s != "" {
			advisory = &s
		}
	}

	result, err := h.useCases.Execute(r.Context(), req.WorkspaceID, input)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, workspaceBashResp{
		ExitCode:          result.ExitCode,
		OutputSha256:      result.OutputSha256,
		DurationMs:        result.DurationMs,
		FilePath:          result.FilePath,
		Lines:             result.Lines,
		SizeBytes:         result.SizeBytes,
		DiagnosticExcerpt: result.DiagnosticExcerpt,
		Analysis:          result.Analysis,
		Truncated:         result.Truncated,
		KBAdvisory:        advisory,
	})
}
