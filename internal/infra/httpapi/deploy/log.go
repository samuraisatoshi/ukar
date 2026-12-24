package deployhttp

import (
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	"context"
	"net/http"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

// DeployLogSvc is the log-observability use-case surface.
type DeployLogSvc interface {
	ListByService(ctx context.Context, workspaceID, service string) ([]deploy.Pipeline, error)
}

// logListReq identifies which service's deploy history to return.
type logListReq struct {
	WorkspaceID string `json:"workspace_id"`
	Service     string `json:"service,omitempty"`
}

// logParseReq carries raw log text to be parsed into structured entries.
type logParseReq struct {
	Raw string `json:"raw"`
}

// logParseResp wraps a slice of structured log entries.
type logParseResp struct {
	Entries []logEntry `json:"entries"`
}

type logEntry struct {
	Level   string            `json:"level"`
	Message string            `json:"message"`
	Labels  map[string]string `json:"labels,omitempty"`
}

// logAssessReq carries log lines to be assessed for health.
type logAssessReq struct {
	Lines []string `json:"lines"`
}

// logAssessResp summarises log health.
type logAssessResp struct {
	Status   string       `json:"status"` // "ok" | "warn" | "error"
	Findings []logFinding `json:"findings"`
}

type logFinding struct {
	Severity string `json:"severity"`
	Summary  string `json:"summary"`
	Line     int    `json:"line"`
}

// logListItem is the slim pipeline stub returned by deploy.log-list.
// Use deploy.pipeline-status for the full run.
type logListItem struct {
	ID      string `json:"id"`
	Service string `json:"service"`
	Env     string `json:"env"`
	Status  string `json:"status"`
	Stage   string `json:"stage"`
}

// handleLogList returns recent pipeline runs for a workspace/service.
func (h *DeployHandlers) handleLogList(w http.ResponseWriter, r *http.Request) {
	var req logListReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	pipelines, err := h.d.Log.ListByService(r.Context(), req.WorkspaceID, req.Service)
	if err != nil {
		httputil.WriteError(w, deployErr(err), err.Error())
		return
	}
	items := make([]logListItem, len(pipelines))
	for i, p := range pipelines {
		items[i] = logListItem{ID: p.ID, Service: p.Service, Env: string(p.Env), Status: string(p.Status), Stage: string(p.Stage)}
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"count": len(items), "items": items})
}

// handleLogParse converts raw log text into structured LogEntry records.
// Level detection is best-effort: ERROR/FATAL/WARN/DEBUG/INFO prefixes and
// bracketed tokens are recognised; everything else defaults to INFO.
func (h *DeployHandlers) handleLogParse(w http.ResponseWriter, r *http.Request) {
	var req logParseReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.Raw == "" {
		httputil.WriteError(w, http.StatusBadRequest, "raw is required")
		return
	}

	lines := strings.Split(req.Raw, "\n")
	entries := make([]logEntry, 0, len(lines))
	for _, l := range lines {
		l = strings.TrimSpace(l)
		if l == "" {
			continue
		}
		entries = append(entries, logEntry{
			Level:   detectLogLevel(l),
			Message: l,
			Labels:  map[string]string{},
		})
	}
	httputil.WriteJSON(w, http.StatusOK, logParseResp{Entries: entries})
}

// handleLogAssess scans lines for ERROR/FATAL/WARN patterns and returns a
// health summary plus individual findings.
func (h *DeployHandlers) handleLogAssess(w http.ResponseWriter, r *http.Request) {
	var req logAssessReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if len(req.Lines) == 0 {
		httputil.WriteError(w, http.StatusBadRequest, "lines is required")
		return
	}

	findings := make([]logFinding, 0)
	hasError := false
	hasWarn := false

	for i, line := range req.Lines {
		upper := strings.ToUpper(line)
		switch {
		case strings.Contains(upper, "ERROR") || strings.Contains(upper, "FATAL") || strings.Contains(upper, "EXCEPTION") || strings.Contains(upper, "PANIC"):
			findings = append(findings, logFinding{Severity: "critical", Summary: line, Line: i + 1})
			hasError = true
		case strings.Contains(upper, "WARN"):
			findings = append(findings, logFinding{Severity: "warning", Summary: line, Line: i + 1})
			hasWarn = true
		}
	}

	status := "ok"
	if hasError {
		status = "error"
	} else if hasWarn {
		status = "warn"
	}

	httputil.WriteJSON(w, http.StatusOK, logAssessResp{Status: status, Findings: findings})
}

// detectLogLevel returns a normalised log level from a raw log line.
func detectLogLevel(line string) string {
	upper := strings.ToUpper(line)
	for _, candidate := range []string{"FATAL", "ERROR", "WARN", "WARNING", "DEBUG", "INFO"} {
		if strings.HasPrefix(upper, candidate) ||
			strings.Contains(upper, "["+candidate+"]") ||
			strings.Contains(upper, " "+candidate+" ") {
			if candidate == "WARNING" {
				return "WARN"
			}
			return candidate
		}
	}
	return "INFO"
}
