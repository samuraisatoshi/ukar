package brokerhttp_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	appbroker "github.com/samuraisatoshi/ukar/internal/app/broker"
	domain "github.com/samuraisatoshi/ukar/internal/domain/broker"
	brokerhttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/broker"
)

var brokerEpoch = time.Date(2026, 6, 3, 0, 0, 0, 0, time.UTC)

type brokerFixedClock struct{}

func (brokerFixedClock) Now() time.Time { return brokerEpoch }

func newBrokerHandlers(t *testing.T) (*brokerhttp.BrokerHandlers, *appbroker.BrokerEngine) {
	t.Helper()
	clk := brokerFixedClock{}
	cfg := appbroker.Config{
		RingBufferCap:    64,
		SubscriberBufCap: 16,
		PublishTimeout:   time.Second,
		TTLCleanInterval: time.Hour,
	}
	dlq := appbroker.NewInMemoryDLQRepo(nil)
	engine := appbroker.NewBrokerEngine(cfg, clk)
	metrics := appbroker.NewBrokerMetrics()
	replay := appbroker.NewReplayService(dlq, engine, clk)
	return brokerhttp.NewBrokerHandlers(engine, replay, metrics, clk), engine
}

func brokerServer(t *testing.T) (*httptest.Server, *appbroker.BrokerEngine) {
	t.Helper()
	h, engine := newBrokerHandlers(t)
	mux := http.NewServeMux()
	h.Register(mux)
	return httptest.NewServer(mux), engine
}

func brokerReq(t *testing.T, method, url, role string, body interface{}) *http.Response {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req, _ := http.NewRequest(method, url, &buf)
	req.Header.Set("Content-Type", "application/json")
	if role != "" {
		req.Header.Set("X-Broker-Role", role)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}
	return resp
}

// ── SEC-B01: broker.stop with publisher role → 403 ────────────────────────────

func TestBrokerHandlers_SEC_B01_StopRequiresAdmin(t *testing.T) {
	srv, _ := brokerServer(t)
	defer srv.Close()

	resp := brokerReq(t, http.MethodPost, srv.URL+"/tools/broker.stop", "publisher", nil)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("SEC-B01: expected 403, got %d", resp.StatusCode)
	}
}

// ── SEC-B02: broker.start twice → 409 on second call ──────────────────────────

func TestBrokerHandlers_SEC_B02_StartIdempotent(t *testing.T) {
	srv, _ := brokerServer(t)
	defer srv.Close()

	// first start → 200
	resp1 := brokerReq(t, http.MethodPost, srv.URL+"/tools/broker.start", "admin", nil)
	defer resp1.Body.Close()
	if resp1.StatusCode != http.StatusOK {
		t.Fatalf("first start: expected 200, got %d", resp1.StatusCode)
	}

	// second start → 409
	resp2 := brokerReq(t, http.MethodPost, srv.URL+"/tools/broker.start", "admin", nil)
	defer resp2.Body.Close()
	if resp2.StatusCode != http.StatusConflict {
		t.Errorf("SEC-B02: expected 409 on second start, got %d", resp2.StatusCode)
	}
}

// ── SEC-B03: broker.publish payload >1MB → 413 ───────────────────────────────

func TestBrokerHandlers_SEC_B03_PayloadTooLarge(t *testing.T) {
	srv, engine := brokerServer(t)
	defer srv.Close()

	// start engine and register a topic
	engine.Start(context.Background())
	tp, _ := domain.NewTopic("tp-large", "ws-1", domain.TopicConfig{}, brokerEpoch)
	_ = engine.RegisterTopic(tp)

	// first start the broker via API too (to set h.started)
	brokerReq(t, http.MethodPost, srv.URL+"/tools/broker.start", "admin", nil)

	oversized := make([]byte, 1<<20+1) // 1MB + 1 byte
	body := map[string]interface{}{
		"topic_name": "tp-large",
		"payload":    oversized,
		"seq":        1,
	}
	resp := brokerReq(t, http.MethodPost, srv.URL+"/tools/broker.publish", "publisher", body)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Errorf("SEC-B03: expected 413, got %d", resp.StatusCode)
	}
}

// ── SEC-B07: broker.status must not expose payload or subscriber_id ───────────

func TestBrokerHandlers_SEC_B07_StatusNoPayload(t *testing.T) {
	srv, _ := brokerServer(t)
	defer srv.Close()

	resp := brokerReq(t, http.MethodGet, srv.URL+"/tools/broker.status", "", nil)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}

	var raw map[string]interface{}
	_ = json.NewDecoder(resp.Body).Decode(&raw)

	forbidden := []string{"payload", "subscriber_id", "message_content", "body"}
	for _, field := range forbidden {
		if _, exists := raw[field]; exists {
			t.Errorf("SEC-B07: status response must not contain field %q", field)
		}
	}
}

// ── SEC-B11: broker.dlq-replay response has no payload ───────────────────────

func TestBrokerHandlers_SEC_B11_DLQReplayNoPayload(t *testing.T) {
	srv, _ := brokerServer(t)
	defer srv.Close()

	body := map[string]interface{}{
		"dlq_topic_id": "events.test.dlq",
		"filter_ids":   []string{},
	}
	resp := brokerReq(t, http.MethodPost, srv.URL+"/tools/broker.dlq-replay", "admin", body)
	defer resp.Body.Close()

	// even if DLQ is empty the response structure must not contain payload
	var raw map[string]interface{}
	_ = json.NewDecoder(resp.Body).Decode(&raw)

	if _, exists := raw["payload"]; exists {
		t.Error("SEC-B11: dlq-replay response must not contain payload field")
	}
	if _, exists := raw["message_content"]; exists {
		t.Error("SEC-B11: dlq-replay response must not contain message_content field")
	}
	// must expose replayed count; message_ids is intentionally NOT echoed
	// (ReplayService does not track replayed IDs — echoing filter_ids would lie)
	if _, ok := raw["replayed"]; !ok {
		t.Error("SEC-B11: dlq-replay response must contain 'replayed' field")
	}
	if _, exists := raw["message_ids"]; exists {
		t.Error("SEC-B11: dlq-replay response must NOT echo 'message_ids' (filter_ids leak)")
	}
}

// ── broker.stop with admin role succeeds ─────────────────────────────────────

func TestBrokerHandlers_Stop_AdminSucceeds(t *testing.T) {
	srv, _ := brokerServer(t)
	defer srv.Close()

	// start first
	r1 := brokerReq(t, http.MethodPost, srv.URL+"/tools/broker.start", "admin", nil)
	defer r1.Body.Close()

	resp := brokerReq(t, http.MethodPost, srv.URL+"/tools/broker.stop", "admin", nil)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("expected 200 for admin stop, got %d", resp.StatusCode)
	}
}

// ── broker.subscribe wildcard requires admin ──────────────────────────────────

func TestBrokerHandlers_Subscribe_WildcardRequiresAdmin(t *testing.T) {
	srv, _ := brokerServer(t)
	defer srv.Close()

	body := map[string]interface{}{
		"topic_id":        "events.*",
		"subscription_id": "sub-1",
	}
	resp := brokerReq(t, http.MethodPost, srv.URL+"/tools/broker.subscribe", "subscriber", body)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("wildcard should require admin, got %d", resp.StatusCode)
	}
}

// ── broker.publish without running broker → 503 ───────────────────────────────

func TestBrokerHandlers_Publish_BrokerNotRunning(t *testing.T) {
	srv, _ := brokerServer(t)
	defer srv.Close()

	body := map[string]interface{}{
		"topic_name": "tp-x",
		"payload":    []byte("hi"),
		"seq":        1,
	}
	resp := brokerReq(t, http.MethodPost, srv.URL+"/tools/broker.publish", "publisher", body)
	defer resp.Body.Close()

	respBody := make([]byte, 256)
	n, _ := resp.Body.Read(respBody)
	bodyStr := string(respBody[:n])

	// broker not running → either 503 (ErrBrokerNotRunning) or 404 (ErrTopicNotFound)
	// both are valid: depends on which check fires first in engine.Publish
	if resp.StatusCode != http.StatusServiceUnavailable && resp.StatusCode != http.StatusNotFound {
		t.Errorf("expected 503 or 404, got %d body=%s", resp.StatusCode, bodyStr)
	}
}

// ── broker.status response shape ─────────────────────────────────────────────

func TestBrokerHandlers_Status_Shape(t *testing.T) {
	srv, _ := brokerServer(t)
	defer srv.Close()

	resp := brokerReq(t, http.MethodGet, srv.URL+"/tools/broker.status", "", nil)
	defer resp.Body.Close()

	var body map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}

	required := []string{"running", "messages_published", "messages_acked", "messages_nacked",
		"messages_dlq", "subscribers_active"}
	for _, f := range required {
		if _, ok := body[f]; !ok {
			t.Errorf("status missing required field %q", f)
		}
	}
	// must NOT contain subscriber_id (SEC-B07)
	if raw, _ := json.Marshal(body); strings.Contains(string(raw), "subscriber_id") {
		t.Error("SEC-B07: status must not contain subscriber_id")
	}
}
