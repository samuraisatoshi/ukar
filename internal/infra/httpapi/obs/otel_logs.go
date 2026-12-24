package obshttp

// OTLP/HTTP-JSON logs receiver (CD-673). Ingests Claude Code's `api_request`
// log events and records per-request token usage via the idempotent recorder
// (CD-670 dedups by request_id, which covers OTLP at-least-once re-delivery).
// Only the logs signal is handled; metrics (claude_code.token.usage) are out of
// scope. http/json is used so no protobuf/grpc dependency is required.

import (
	"context"
	"net/http"
	"strconv"

	"github.com/samuraisatoshi/ukar/internal/domain/tokenmetrics"
)

// OTelLogsSvc is the recorder surface (satisfied by tokenmetrics.UseCases).
type OTelLogsSvc interface {
	Record(ctx context.Context, cmd tokenmetrics.RecordCmd) (tokenmetrics.TokenRecord, error)
}

// OTelLogsHandler ingests OTLP/JSON logs at POST /v1/logs.
type OTelLogsHandler struct {
	svc         OTelLogsSvc
	workspaceID string // boot-time default; overridden per-request by X-Ukar-Workspace
}

// NewOTelLogsHandler constructs the handler.
// workspaceID is the boot-time default used when X-Ukar-Workspace header is absent.
func NewOTelLogsHandler(svc OTelLogsSvc, workspaceID string) *OTelLogsHandler {
	return &OTelLogsHandler{svc: svc, workspaceID: workspaceID}
}

// effectiveWS returns the workspace bound to this request.
func (h *OTelLogsHandler) effectiveWS(r *http.Request) string {
	if ws := r.Header.Get("X-Ukar-Workspace"); ws != "" {
		return ws
	}
	return h.workspaceID
}

// Register attaches the OTLP logs endpoint to mux.
func (h *OTelLogsHandler) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/logs", h.handleLogs)
}

// ── OTLP/JSON logs wire model (subset we consume) ─────────────────────────────
// Per the OTLP/JSON encoding, integer values are serialized as strings (intValue).

type otlpAnyValue struct {
	StringValue *string  `json:"stringValue,omitempty"`
	IntValue    *string  `json:"intValue,omitempty"`
	BoolValue   *bool    `json:"boolValue,omitempty"`
	DoubleValue *float64 `json:"doubleValue,omitempty"`
}

type otlpKeyValue struct {
	Key   string       `json:"key"`
	Value otlpAnyValue `json:"value"`
}

type otlpLogRecord struct {
	Body       otlpAnyValue   `json:"body"`
	Attributes []otlpKeyValue `json:"attributes"`
}

type otlpScopeLogs struct {
	LogRecords []otlpLogRecord `json:"logRecords"`
}

type otlpResourceLogs struct {
	Resource struct {
		Attributes []otlpKeyValue `json:"attributes"`
	} `json:"resource"`
	ScopeLogs []otlpScopeLogs `json:"scopeLogs"`
}

type otlpLogsPayload struct {
	ResourceLogs []otlpResourceLogs `json:"resourceLogs"`
}

// attrMap indexes a key/value attribute list for lookup.
func attrMap(kvs []otlpKeyValue) map[string]otlpAnyValue {
	m := make(map[string]otlpAnyValue, len(kvs))
	for _, kv := range kvs {
		m[kv.Key] = kv.Value
	}
	return m
}

// strVal returns the string form of an attribute (stringValue, or intValue verbatim).
func strVal(v otlpAnyValue) string {
	if v.StringValue != nil {
		return *v.StringValue
	}
	if v.IntValue != nil {
		return *v.IntValue
	}
	return ""
}

// intVal parses an integer attribute. OTLP/JSON encodes intValue as a string;
// doubleValue is accepted as a fallback. Returns (value, present).
func intVal(v otlpAnyValue) (int64, bool) {
	if v.IntValue != nil {
		n, err := strconv.ParseInt(*v.IntValue, 10, 64)
		if err != nil {
			return 0, false
		}
		return n, true
	}
	if v.DoubleValue != nil {
		return int64(*v.DoubleValue), true
	}
	return 0, false
}

// firstNonEmpty returns the first non-empty string.
func firstNonEmpty(vals ...string) string {
	for _, s := range vals {
		if s != "" {
			return s
		}
	}
	return ""
}

// handleLogs parses an OTLP/JSON logs export and records every api_request event.
// Records are identified structurally (request_id + input/output tokens) rather
// than by event name, so the receiver is robust to where the event tag lives.
// On a recorder error it returns 500 so the OTLP exporter retries (dedup makes
// the retry safe); non-token records are ignored. Response is an empty OTLP
// ExportLogsServiceResponse (full success).
func (h *OTelLogsHandler) handleLogs(w http.ResponseWriter, r *http.Request) {
	var p otlpLogsPayload
	if !decodeJSON(w, r, &p) {
		return
	}
	ws := h.effectiveWS(r)
	for _, rl := range p.ResourceLogs {
		res := attrMap(rl.Resource.Attributes)
		for _, sl := range rl.ScopeLogs {
			for i := range sl.LogRecords {
				a := attrMap(sl.LogRecords[i].Attributes)
				reqID := strVal(a["request_id"])
				inTok, hasIn := intVal(a["input_tokens"])
				outTok, hasOut := intVal(a["output_tokens"])
				if reqID == "" || (!hasIn && !hasOut) {
					continue // not an api_request token event
				}
				cmd := tokenmetrics.RecordCmd{
					RequestID:    reqID,
					WorkspaceID:  firstNonEmpty(strVal(res["ukar.workspace_id"]), strVal(a["ukar.workspace_id"]), ws),
					AgentID:      firstNonEmpty(strVal(res["ukar.agent_id"]), strVal(a["ukar.agent_id"]), strVal(res["user.email"]), "claude-code"),
					CardID:       firstNonEmpty(strVal(res["ukar.card_id"]), strVal(a["ukar.card_id"])),
					SprintID:     firstNonEmpty(strVal(res["ukar.sprint_id"]), strVal(a["ukar.sprint_id"])),
					Model:        firstNonEmpty(strVal(a["model"]), "unknown"),
					Operation:    tokenmetrics.OpUnknown,
					InputTokens:  inTok,
					OutputTokens: outTok,
				}
				if _, err := h.svc.Record(r.Context(), cmd); err != nil {
					writeError(w, http.StatusInternalServerError, err.Error())
					return
				}
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{})
}

