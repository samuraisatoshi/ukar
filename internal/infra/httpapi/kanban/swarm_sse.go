package kbhttp

import (
	"encoding/json"
	"log/slog"
	"net/http"

	swarmapp "github.com/samuraisatoshi/ukar/internal/app/swarm"
	"github.com/samuraisatoshi/ukar/internal/domain/swarm"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// sseEvent is the wire DTO for a swarm.SwarmEvent. The domain event embeds
// value objects with unexported fields, so a flat struct is marshalled instead
// of the event itself. Only the payload fields relevant to the event kind are
// populated; the rest are omitted.
type sseEvent struct {
	ID       string `json:"id"`
	WorkerID string `json:"workerId"`
	At       int64  `json:"at"`
	Kind     string `json:"kind"`
	CardRef  string `json:"cardRef,omitempty"`
	Tail     string `json:"tail,omitempty"`
	TailAt   int64  `json:"tailAt,omitempty"`
	Reason   string `json:"reason,omitempty"`
	Err      string `json:"err,omitempty"`
}

// toSSEEvent flattens a domain event into its wire DTO.
func toSSEEvent(e swarm.SwarmEvent) sseEvent {
	return sseEvent{
		ID:       e.ID,
		WorkerID: e.WorkerID.String(),
		At:       e.At,
		Kind:     string(e.Kind),
		CardRef:  e.CardRef.String(),
		Tail:     e.Activity.Tail,
		TailAt:   e.Activity.At,
		Reason:   e.Reason,
		Err:      e.Err,
	}
}

// SwarmEventsHandler streams a worker's SwarmEvents to the client as
// Server-Sent Events: GET /swarm/events?worker_id=<id>.
//
// The worker_id query parameter is validated through swarm.NewWorkerID (input
// validation, CD-352); a missing or blank value is a 400. Each event is written
// as "data: <json>\n\n" and flushed immediately. The handler subscribes to the
// emitter for the duration of the request and unsubscribes — and returns — as
// soon as the client disconnects (request context cancelled). Bearer-token auth
// is enforced upstream by the RequireToken middleware (timing-safe comparison).
func SwarmEventsHandler(emitter swarm.SwarmEmitter) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		workerID, err := swarm.NewWorkerID(r.URL.Query().Get("worker_id"))
		if err != nil {
			httputil.WriteError(w, http.StatusBadRequest, "worker_id is required")
			return
		}

		flusher, ok := w.(http.Flusher)
		if !ok {
			httputil.WriteError(w, http.StatusInternalServerError, "streaming unsupported")
			return
		}

		ch, unsubscribe := emitter.Subscribe(workerID)
		defer unsubscribe()

		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")
		w.WriteHeader(http.StatusOK)
		flusher.Flush()

		ctx := r.Context()
		for {
			select {
			case <-ctx.Done():
				return
			case event, open := <-ch:
				if !open {
					return
				}
				payload, err := json.Marshal(toSSEEvent(event))
				if err != nil {
					slog.Error("swarm SSE: marshal event failed", "worker_id", workerID, "err", err)
					continue
				}
				if _, err := w.Write([]byte("data: " + string(payload) + "\n\n")); err != nil {
					return
				}
				flusher.Flush()
			}
		}
	}
}

// SwarmSnapshotHandler returns the projection's current workerID → status map
// as JSON: GET /swarm/snapshot. Bearer-token auth is enforced upstream by the
// RequireToken middleware.
func SwarmSnapshotHandler(projection *swarmapp.SwarmProjection) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		httputil.WriteJSON(w, http.StatusOK, projection.Snapshot())
	}
}
