package obshttp

// OTLP/HTTP-JSON metrics receiver (CD-734). Ingests Claude Code's
// `claude_code.token.usage` counter and records per-type token usage via the
// idempotent recorder (CD-670). Complements the logs receiver (CD-673): logs
// carry per-request `api_request` events (with request_id); metrics carry the
// canonical token counter — which is what Claude Code actually exports for
// token usage. http/json is used so no protobuf/grpc dependency is required.
//
// Cumulative vs delta: token.usage is a monotonic Sum, cumulative by default
// (each export re-sends the running total → naive summing double-counts).
// Activation MUST set OTEL_EXPORTER_OTLP_METRICS_TEMPORALITY_PREFERENCE=delta so
// each export is an increment. With no request_id on metric points, idempotency
// (OTLP at-least-once re-delivery) is covered by deriving a stable synthetic
// RequestID from session.id + timeUnixNano + type + model (CD-670 dedups it).

import (
	"context"
	"net/http"
	"strconv"

	"github.com/samuraisatoshi/ukar/internal/domain/tokenmetrics"
)

// tokenUsageMetric is the metric name Claude Code uses for token counters.
const tokenUsageMetric = "claude_code.token.usage"

// OTelMetricsHandler ingests OTLP/JSON metrics at POST /v1/metrics.
type OTelMetricsHandler struct {
	svc         OTelLogsSvc // same Record surface as the logs receiver
	workspaceID string      // boot-time default; overridden per-request by X-Ukar-Workspace
}

// NewOTelMetricsHandler constructs the handler. workspaceID is the boot-time
// default used when the X-Ukar-Workspace header is absent.
func NewOTelMetricsHandler(svc OTelLogsSvc, workspaceID string) *OTelMetricsHandler {
	return &OTelMetricsHandler{svc: svc, workspaceID: workspaceID}
}

func (h *OTelMetricsHandler) effectiveWS(r *http.Request) string {
	if ws := r.Header.Get("X-Ukar-Workspace"); ws != "" {
		return ws
	}
	return h.workspaceID
}

// Register attaches the OTLP metrics endpoint to mux.
func (h *OTelMetricsHandler) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/metrics", h.handleMetrics)
}

// ── OTLP/JSON metrics wire model (subset we consume) ──────────────────────────
// A NumberDataPoint carries its value in asInt (string-encoded) or asDouble.

type otlpNumberDataPoint struct {
	Attributes   []otlpKeyValue `json:"attributes"`
	TimeUnixNano string         `json:"timeUnixNano"`
	AsInt        *string        `json:"asInt,omitempty"`
	AsDouble     *float64       `json:"asDouble,omitempty"`
}

type otlpDataPoints struct {
	DataPoints []otlpNumberDataPoint `json:"dataPoints"`
}

type otlpMetric struct {
	Name  string          `json:"name"`
	Sum   *otlpDataPoints `json:"sum,omitempty"`
	Gauge *otlpDataPoints `json:"gauge,omitempty"`
}

type otlpScopeMetrics struct {
	Metrics []otlpMetric `json:"metrics"`
}

type otlpResourceMetrics struct {
	Resource struct {
		Attributes []otlpKeyValue `json:"attributes"`
	} `json:"resource"`
	ScopeMetrics []otlpScopeMetrics `json:"scopeMetrics"`
}

type otlpMetricsPayload struct {
	ResourceMetrics []otlpResourceMetrics `json:"resourceMetrics"`
}

// dpValue returns the data point's numeric value (asInt string or asDouble) and
// whether a value was present.
func dpValue(dp otlpNumberDataPoint) (int64, bool) {
	if dp.AsInt != nil {
		n, err := strconv.ParseInt(*dp.AsInt, 10, 64)
		if err != nil {
			return 0, false
		}
		return n, true
	}
	if dp.AsDouble != nil {
		return int64(*dp.AsDouble), true
	}
	return 0, false
}

// handleMetrics parses an OTLP/JSON metrics export and records every
// claude_code.token.usage data point. Non-matching metrics and zero/empty points
// are ignored. On a recorder error it returns 500 so the OTLP exporter retries
// (the synthetic-request_id dedup makes the retry safe).
func (h *OTelMetricsHandler) handleMetrics(w http.ResponseWriter, r *http.Request) {
	var p otlpMetricsPayload
	if !decodeJSON(w, r, &p) {
		return
	}
	ws := h.effectiveWS(r)
	for _, rm := range p.ResourceMetrics {
		res := attrMap(rm.Resource.Attributes)
		session := firstNonEmpty(strVal(res["session.id"]), strVal(res["session_id"]))
		for _, sm := range rm.ScopeMetrics {
			for _, m := range sm.Metrics {
				if m.Name != tokenUsageMetric {
					continue
				}
				points := m.Sum
				if points == nil {
					points = m.Gauge
				}
				if points == nil {
					continue
				}
				for _, dp := range points.DataPoints {
					if err := h.recordPoint(r.Context(), res, ws, session, dp); err != nil {
						writeError(w, http.StatusInternalServerError, err.Error())
						return
					}
				}
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{})
}

// recordPoint maps a single token.usage data point to a RecordCmd. The `type`
// attribute (input|output|cacheRead|cacheCreation) selects the token field;
// only input/output carry cost in v1 (cache pricing differs — out of scope).
func (h *OTelMetricsHandler) recordPoint(ctx context.Context, res map[string]otlpAnyValue, ws, session string, dp otlpNumberDataPoint) error {
	val, ok := dpValue(dp)
	if !ok || val <= 0 {
		return nil
	}
	a := attrMap(dp.Attributes)
	var in, out int64
	switch strVal(a["type"]) {
	case "input":
		in = val
	case "output":
		out = val
	default:
		return nil // cacheRead/cacheCreation/other: ignored in v1
	}
	model := firstNonEmpty(strVal(a["model"]), strVal(res["model"]), "unknown")
	// Stable synthetic id so OTLP at-least-once re-delivery dedups (CD-670).
	reqID := firstNonEmpty(session, "session") + "|" + dp.TimeUnixNano + "|" + strVal(a["type"]) + "|" + model
	_, err := h.svc.Record(ctx, tokenmetrics.RecordCmd{
		RequestID:    reqID,
		WorkspaceID:  firstNonEmpty(strVal(res["ukar.workspace_id"]), strVal(a["ukar.workspace_id"]), ws),
		AgentID:      firstNonEmpty(strVal(res["ukar.agent_id"]), strVal(a["ukar.agent_id"]), strVal(res["user.email"]), "claude-code"),
		CardID:       firstNonEmpty(strVal(res["ukar.card_id"]), strVal(a["ukar.card_id"])),
		SprintID:     firstNonEmpty(strVal(res["ukar.sprint_id"]), strVal(a["ukar.sprint_id"])),
		Model:        model,
		Operation:    tokenmetrics.OpUnknown,
		InputTokens:  in,
		OutputTokens: out,
	})
	return err
}
