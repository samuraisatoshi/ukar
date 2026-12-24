package brokerhttp

import (
	"context"
	"net/http"
	"strings"
	"time"

	appbroker "github.com/samuraisatoshi/ukar/internal/app/broker"
	domain "github.com/samuraisatoshi/ukar/internal/domain/broker"
	httputil "github.com/samuraisatoshi/ukar/internal/infra/httputil"
	"github.com/google/uuid"
)

const brokerMaxPayloadBytes = 1 << 20 // 1 MB (SEC-B03)

// brokerRole constants mirror domain.SubscriberRole but are validated
// from the X-Broker-Role request header without importing the domain package
// at the HTTP boundary.
const (
	brokerRolePublisher  = "publisher"
	brokerRoleSubscriber = "subscriber"
	brokerRoleAdmin      = "admin"
	brokerRoleOperator   = "operator"
)

// BrokerHandlers wires broker app services to HTTP endpoints.
type BrokerHandlers struct {
	engine  *appbroker.BrokerEngine
	replay  *appbroker.ReplayService
	metrics *appbroker.BrokerMetrics
	clock   domain.Clock
	// rate limiter: 10 replay requests/s per caller key
	replayLimiter *tokenBucket
	// started tracks whether Start has been called (for 409 guard)
	started bool
}

// NewBrokerHandlers constructs BrokerHandlers.
func NewBrokerHandlers(
	engine *appbroker.BrokerEngine,
	replay *appbroker.ReplayService,
	metrics *appbroker.BrokerMetrics,
	clock domain.Clock,
) *BrokerHandlers {
	return &BrokerHandlers{
		engine:        engine,
		replay:        replay,
		metrics:       metrics,
		clock:         clock,
		replayLimiter: newTokenBucket(10, time.Second),
	}
}

// Register attaches all broker.* endpoints to mux.
func (h *BrokerHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/broker.start", h.handleStart)
	mux.HandleFunc("POST /tools/broker.stop", h.handleStop)
	mux.HandleFunc("GET /tools/broker.status", h.handleStatus)
	mux.HandleFunc("POST /tools/broker.publish", h.handlePublish)
	mux.HandleFunc("POST /tools/broker.subscribe", h.handleSubscribe)
	mux.HandleFunc("POST /tools/broker.dlq-replay", h.handleDLQReplay)
}

// ── broker.start ──────────────────────────────────────────────────────────────

func (h *BrokerHandlers) handleStart(w http.ResponseWriter, r *http.Request) {
	role := brokerRoleFromHeader(r)
	if role != brokerRoleAdmin && role != brokerRoleOperator {
		httputil.WriteError(w, http.StatusForbidden, "broker.start requires admin or operator role")
		return
	}
	if h.started {
		httputil.WriteError(w, http.StatusConflict, "broker already running") // SEC-B02
		return
	}
	h.engine.Start(context.Background())
	h.started = true
	httputil.WriteJSON(w, http.StatusOK, map[string]string{"status": "started"})
}

// ── broker.stop ───────────────────────────────────────────────────────────────

func (h *BrokerHandlers) handleStop(w http.ResponseWriter, r *http.Request) {
	role := brokerRoleFromHeader(r)
	if role != brokerRoleAdmin { // SEC-B01: only admin may stop
		httputil.WriteError(w, http.StatusForbidden, "broker.stop requires admin role")
		return
	}
	h.engine.Stop()
	h.metrics.Reset()
	h.started = false
	httputil.WriteJSON(w, http.StatusOK, map[string]string{"status": "stopped"})
}

// ── broker.status ─────────────────────────────────────────────────────────────

// brokerStatusResp is the broker.status response — deliberately omits any
// payload or subscriber identity fields (SEC-B07).
type brokerStatusResp struct {
	Running           bool               `json:"running"`
	MessagesPublished int64              `json:"messages_published"`
	MessagesAcked     int64              `json:"messages_acked"`
	MessagesNacked    int64              `json:"messages_nacked"`
	MessagesDLQ       int64              `json:"messages_dlq"`
	SubscribersActive int64              `json:"subscribers_active"`
	Throughput        map[string]float64 `json:"throughput_per_topic"`
	DLQDepth          map[string]int64   `json:"dlq_depth"`
}

func (h *BrokerHandlers) handleStatus(w http.ResponseWriter, _ *http.Request) {
	snap := h.metrics.Snapshot(h.clock.Now())
	resp := brokerStatusResp{
		Running:           h.started,
		MessagesPublished: snap.MessagesPublished,
		MessagesAcked:     snap.MessagesAcked,
		MessagesNacked:    snap.MessagesNacked,
		MessagesDLQ:       snap.MessagesDLQ,
		SubscribersActive: snap.SubscribersActive,
		Throughput:        snap.Throughput,
		DLQDepth:          snap.DLQDepth,
		// TopicBufferDepth and any subscriber identity deliberately excluded (SEC-B07)
	}
	httputil.WriteJSON(w, http.StatusOK, resp)
}

// ── broker.publish ────────────────────────────────────────────────────────────

type brokerPublishReq struct {
	TopicName string            `json:"topic_name"`
	Payload   []byte            `json:"payload"`
	Headers   map[string]string `json:"headers"`
	Seq       uint64            `json:"seq"`
}

func (h *BrokerHandlers) handlePublish(w http.ResponseWriter, r *http.Request) {
	role := brokerRoleFromHeader(r)
	if role != brokerRolePublisher && role != brokerRoleAdmin {
		httputil.WriteError(w, http.StatusForbidden, "broker.publish requires publisher or admin role")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, brokerMaxPayloadBytes)
	var req brokerPublishReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}

	// SEC-B03: check payload size explicitly (MaxBytesReader covers body; this guards base64-decoded payload)
	if len(req.Payload) > brokerMaxPayloadBytes {
		httputil.WriteError(w, http.StatusRequestEntityTooLarge, "payload exceeds 1 MB limit")
		return
	}
	if req.TopicName == "" {
		httputil.WriteError(w, http.StatusBadRequest, "topic_name is required")
		return
	}
	if req.Seq == 0 {
		httputil.WriteError(w, http.StatusBadRequest, "seq must be > 0")
		return
	}

	msg, err := domain.NewMessage(uuid.New().String(), req.TopicName, req.Payload, req.Headers, req.Seq, h.clock.Now())
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}

	if pubErr := h.engine.Publish(msg); pubErr != nil {
		switch pubErr {
		case appbroker.ErrTopicNotFound:
			httputil.WriteError(w, http.StatusNotFound, pubErr.Error())
		case appbroker.ErrBrokerNotRunning:
			httputil.WriteError(w, http.StatusServiceUnavailable, pubErr.Error())
		case appbroker.ErrPublishTimeout:
			httputil.WriteError(w, http.StatusServiceUnavailable, pubErr.Error())
		default:
			httputil.WriteError(w, http.StatusInternalServerError, pubErr.Error())
		}
		return
	}

	h.metrics.RecordPublish(req.TopicName, h.clock.Now())
	httputil.WriteJSON(w, http.StatusOK, map[string]string{"message_id": msg.ID(), "status": "published"})
}

// ── broker.subscribe ──────────────────────────────────────────────────────────

type brokerSubscribeReq struct {
	TopicID        string `json:"topic_id"`
	SubscriptionID string `json:"subscription_id"`
}

type brokerSubscribeResp struct {
	SubscriptionID string `json:"subscription_id"`
	TopicID        string `json:"topic_id"`
	// Omits channel handle — messages delivered via SSE or polling in a future card
}

func (h *BrokerHandlers) handleSubscribe(w http.ResponseWriter, r *http.Request) {
	role := brokerRoleFromHeader(r)
	if role != brokerRoleSubscriber && role != brokerRoleAdmin {
		httputil.WriteError(w, http.StatusForbidden, "broker.subscribe requires subscriber or admin role")
		return
	}

	var req brokerSubscribeReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.TopicID == "" || req.SubscriptionID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "topic_id and subscription_id are required")
		return
	}
	// wildcard topics require admin
	if strings.Contains(req.TopicID, "*") && role != brokerRoleAdmin {
		httputil.WriteError(w, http.StatusForbidden, "wildcard topic subscription requires admin role")
		return
	}

	if _, err := h.engine.Subscribe(req.TopicID, req.SubscriptionID); err != nil {
		switch err {
		case appbroker.ErrTopicNotFound:
			httputil.WriteError(w, http.StatusNotFound, err.Error())
		case appbroker.ErrBrokerNotRunning:
			httputil.WriteError(w, http.StatusServiceUnavailable, err.Error())
		default:
			httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}

	h.metrics.AddSubscriber(req.TopicID)
	httputil.WriteJSON(w, http.StatusOK, brokerSubscribeResp{
		SubscriptionID: req.SubscriptionID,
		TopicID:        req.TopicID,
	})
}

// ── broker.dlq-replay ────────────────────────────────────────────────────────

type brokerDLQReplayReq struct {
	DLQTopicID string   `json:"dlq_topic_id"`
	FilterIDs  []string `json:"filter_ids,omitempty"`
}

// brokerDLQReplayResp deliberately omits payload content (SEC-B11).
// message_ids is intentionally not exposed: ReplayService does not track the
// actual replayed IDs, so echoing filter_ids would misrepresent the result.
type brokerDLQReplayResp struct {
	Replayed int      `json:"replayed"`
	Errors   []string `json:"errors,omitempty"`
}

func (h *BrokerHandlers) handleDLQReplay(w http.ResponseWriter, r *http.Request) {
	role := brokerRoleFromHeader(r)
	if role != brokerRoleAdmin {
		httputil.WriteError(w, http.StatusForbidden, "broker.dlq-replay requires admin role")
		return
	}

	// rate limit: 10 req/s per caller (SEC-B rate limit)
	callerKey := r.RemoteAddr
	if !h.replayLimiter.Allow(callerKey, h.clock.Now()) {
		httputil.WriteError(w, http.StatusTooManyRequests, "rate limit exceeded: max 10 replay requests/s")
		return
	}

	var req brokerDLQReplayReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.DLQTopicID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "dlq_topic_id is required")
		return
	}

	var filter appbroker.ReplayFilter
	if len(req.FilterIDs) > 0 {
		filter = appbroker.ByIDs(req.FilterIDs)
	} else {
		filter = appbroker.AllMessages()
	}

	result, err := h.replay.DLQReplay(r.Context(), req.DLQTopicID, filter)
	if err != nil {
		if err == appbroker.ErrTopicMismatch {
			httputil.WriteError(w, http.StatusBadRequest, "topic_mismatch: "+err.Error())
			return
		}
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}

	// IDs are not tracked by ReplayService — return count only (SEC-B11).
	// Echoing filter_ids would falsely imply they were the replayed messages.
	httputil.WriteJSON(w, http.StatusOK, brokerDLQReplayResp{
		Replayed: result.Replayed,
		Errors:   result.Errors,
	})
}

// ── helpers ───────────────────────────────────────────────────────────────────

// brokerRoleFromHeader reads the X-Broker-Role header value (lowercase).
func brokerRoleFromHeader(r *http.Request) string {
	return strings.ToLower(strings.TrimSpace(r.Header.Get("X-Broker-Role")))
}
