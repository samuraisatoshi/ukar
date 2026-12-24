//go:build smoke

package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	appbroker "github.com/samuraisatoshi/ukar/internal/app/broker"
	domain "github.com/samuraisatoshi/ukar/internal/domain/broker"
	brokerhttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/broker"
)

// ── helpers ───────────────────────────────────────────────────────────────────

type smokeFixedClock struct{ t time.Time }

func (c smokeFixedClock) Now() time.Time { return c.t }

var smokeEpoch = time.Date(2026, 6, 3, 12, 0, 0, 0, time.UTC)

func smokeBrokerSetup(t *testing.T) (*httptest.Server, *appbroker.BrokerEngine, *appbroker.InMemoryDLQRepo, *appbroker.BrokerMetrics) {
	t.Helper()
	clk := smokeFixedClock{t: smokeEpoch}
	cfg := appbroker.Config{
		RingBufferCap:    256,
		SubscriberBufCap: 128,
		PublishTimeout:   2 * time.Second,
		TTLCleanInterval: time.Hour,
	}
	dlq := appbroker.NewInMemoryDLQRepo(nil)
	engine := appbroker.NewBrokerEngine(cfg, clk)
	metrics := appbroker.NewBrokerMetrics()
	replay := appbroker.NewReplayService(dlq, engine, clk)
	h := brokerhttp.NewBrokerHandlers(engine, replay, metrics, clk)
	mux := http.NewServeMux()
	h.Register(mux)
	return httptest.NewServer(mux), engine, dlq, metrics
}

func brokerPost(t *testing.T, srv *httptest.Server, path, role string, body interface{}) *http.Response {
	t.Helper()
	var buf bytes.Buffer
	_ = json.NewEncoder(&buf).Encode(body)
	req, _ := http.NewRequest(http.MethodPost, srv.URL+path, &buf)
	req.Header.Set("Content-Type", "application/json")
	if role != "" {
		req.Header.Set("X-Broker-Role", role)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST %s: %v", path, err)
	}
	return resp
}

func brokerGet(t *testing.T, srv *httptest.Server, path string) *http.Response {
	t.Helper()
	resp, err := http.Get(srv.URL + path)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	return resp
}

func assertStatus(t *testing.T, label string, resp *http.Response, want int) {
	t.Helper()
	resp.Body.Close()
	if resp.StatusCode != want {
		t.Errorf("%s: expected %d, got %d", label, want, resp.StatusCode)
	}
}

// ── TestBroker039 — full EP-039 flow ─────────────────────────────────────────

func TestBroker039(t *testing.T) {
	srv, engine, dlq, _ := smokeBrokerSetup(t)
	defer srv.Close()

	// ── Flow 1: start broker via API ──────────────────────────────────────────
	t.Run("F1_BrokerStart", func(t *testing.T) {
		resp := brokerPost(t, srv, "/tools/broker.start", "admin", nil)
		assertStatus(t, "broker.start", resp, http.StatusOK)
	})

	// Start engine directly too (for topic registration below)
	engine.Start(context.Background())

	// Register topic
	tp, _ := domain.NewTopic("smoke.events", "ws-smoke", domain.TopicConfig{MaxPayloadBytes: 0}, smokeEpoch)
	if err := engine.RegisterTopic(tp); err != nil {
		t.Fatalf("RegisterTopic: %v", err)
	}

	// ── Flow 2: subscribe 2 consumers ────────────────────────────────────────
	t.Run("F2_Subscribe", func(t *testing.T) {
		for _, subID := range []string{"sub-A", "sub-B"} {
			body := map[string]interface{}{
				"topic_id":        "smoke.events",
				"subscription_id": subID,
			}
			resp := brokerPost(t, srv, "/tools/broker.subscribe", "subscriber", body)
			assertStatus(t, "broker.subscribe "+subID, resp, http.StatusOK)
		}
	})

	// ── Flow 3: publish 10 messages ──────────────────────────────────────────
	t.Run("F3_Publish10", func(t *testing.T) {
		for seq := uint64(1); seq <= 10; seq++ {
			body := map[string]interface{}{
				"topic_name": "smoke.events",
				"payload":    []byte("event-payload"),
				"seq":        seq,
			}
			resp := brokerPost(t, srv, "/tools/broker.publish", "publisher", body)
			assertStatus(t, "broker.publish seq="+string(rune('0'+seq)), resp, http.StatusOK)
		}
		// brief drain window
		time.Sleep(50 * time.Millisecond)
	})

	// ── Flow 4: nack 3 messages → DLQ ───────────────────────────────────────
	t.Run("F4_NackToDLQ", func(t *testing.T) {
		clk := smokeFixedClock{t: smokeEpoch}
		ap := appbroker.NewAckProtocol(appbroker.AckProtocolConfig{
			MaxRetries:  1,
			AckDeadline: 50 * time.Millisecond,
		}, dlq, clk)

		for i := uint64(1); i <= 3; i++ {
			msg, _ := domain.NewMessage(
				"dlq-test-"+string(rune('0'+i)),
				"smoke.events",
				[]byte("fail"),
				nil, i, smokeEpoch,
			)
			_ = ap.Deliver(context.Background(), func(_ context.Context, mc *appbroker.MessageContext) {
				mc.Nack("always fail")
			}, msg)
		}

		entries, _ := dlq.List("smoke.events.dlq")
		if len(entries) != 3 {
			t.Errorf("expected 3 DLQ entries, got %d", len(entries))
		}
	})

	// ── Flow 5: replay from DLQ ───────────────────────────────────────────────
	t.Run("F5_DLQReplay", func(t *testing.T) {
		body := map[string]interface{}{
			"dlq_topic_id": "smoke.events.dlq",
		}
		resp := brokerPost(t, srv, "/tools/broker.dlq-replay", "admin", body)
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("dlq-replay: expected 200, got %d", resp.StatusCode)
		}

		var result map[string]interface{}
		_ = json.NewDecoder(resp.Body).Decode(&result)

		replayed, _ := result["replayed"].(float64)
		if int(replayed) != 3 {
			t.Errorf("expected 3 replayed, got %v", result["replayed"])
		}
		// SEC-B11: no payload in response
		if _, exists := result["payload"]; exists {
			t.Error("SEC-B11: dlq-replay must not include payload in response")
		}
	})

	// ── Flow 6: broker.status shape and security ──────────────────────────────
	t.Run("F6_Status_SEC_B07", func(t *testing.T) {
		resp := brokerGet(t, srv, "/tools/broker.status")
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("broker.status: expected 200, got %d", resp.StatusCode)
		}
		var body map[string]interface{}
		_ = json.NewDecoder(resp.Body).Decode(&body)
		for _, forbidden := range []string{"payload", "subscriber_id"} {
			if _, exists := body[forbidden]; exists {
				t.Errorf("SEC-B07: status must not contain %q", forbidden)
			}
		}
	})

	// ── Flow 7: stop → no goroutine leak ─────────────────────────────────────
	t.Run("F7_Stop_NoLeak", func(t *testing.T) {
		done := make(chan struct{})
		go func() {
			engine.Stop()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Error("engine.Stop() hung — possible goroutine leak")
		}
	})

	// ── SEC tests (B01..B12) ──────────────────────────────────────────────────
	t.Run("SEC_B01_StopPublisherForbidden", func(t *testing.T) {
		resp := brokerPost(t, srv, "/tools/broker.stop", "publisher", nil)
		assertStatus(t, "SEC-B01", resp, http.StatusForbidden)
	})

	t.Run("SEC_B02_StartTwice409", func(t *testing.T) {
		// engine already started above; second API start → 409
		resp := brokerPost(t, srv, "/tools/broker.start", "admin", nil)
		assertStatus(t, "SEC-B02", resp, http.StatusConflict)
	})

	t.Run("SEC_B03_PayloadOverLimit", func(t *testing.T) {
		oversized := make([]byte, 1<<20+1)
		body := map[string]interface{}{
			"topic_name": "smoke.events",
			"payload":    oversized,
			"seq":        999,
		}
		resp := brokerPost(t, srv, "/tools/broker.publish", "publisher", body)
		assertStatus(t, "SEC-B03", resp, http.StatusRequestEntityTooLarge)
	})

	t.Run("SEC_B04_PublishRequiresRole", func(t *testing.T) {
		body := map[string]interface{}{
			"topic_name": "smoke.events",
			"payload":    []byte("x"),
			"seq":        1,
		}
		resp := brokerPost(t, srv, "/tools/broker.publish", "subscriber", body)
		assertStatus(t, "SEC-B04", resp, http.StatusForbidden)
	})

	t.Run("SEC_B05_SubscribeRequiresRole", func(t *testing.T) {
		body := map[string]interface{}{
			"topic_id":        "smoke.events",
			"subscription_id": "sub-X",
		}
		resp := brokerPost(t, srv, "/tools/broker.subscribe", "publisher", body)
		assertStatus(t, "SEC-B05", resp, http.StatusForbidden)
	})

	t.Run("SEC_B06_WildcardRequiresAdmin", func(t *testing.T) {
		body := map[string]interface{}{
			"topic_id":        "smoke.*",
			"subscription_id": "sub-wild",
		}
		resp := brokerPost(t, srv, "/tools/broker.subscribe", "subscriber", body)
		assertStatus(t, "SEC-B06", resp, http.StatusForbidden)
	})

	t.Run("SEC_B08_DLQReplayRequiresAdmin", func(t *testing.T) {
		body := map[string]interface{}{"dlq_topic_id": "smoke.events.dlq"}
		resp := brokerPost(t, srv, "/tools/broker.dlq-replay", "publisher", body)
		assertStatus(t, "SEC-B08", resp, http.StatusForbidden)
	})

	t.Run("SEC_B09_TopicNameInjectionRejected", func(t *testing.T) {
		// empty topic_name must be rejected (not silently used)
		body := map[string]interface{}{
			"topic_name": "",
			"payload":    []byte("x"),
			"seq":        1,
		}
		resp := brokerPost(t, srv, "/tools/broker.publish", "publisher", body)
		assertStatus(t, "SEC-B09", resp, http.StatusBadRequest)
	})

	t.Run("SEC_B10_ZeroSeqRejected", func(t *testing.T) {
		body := map[string]interface{}{
			"topic_name": "smoke.events",
			"payload":    []byte("x"),
			"seq":        0,
		}
		resp := brokerPost(t, srv, "/tools/broker.publish", "publisher", body)
		assertStatus(t, "SEC-B10", resp, http.StatusBadRequest)
	})

	t.Run("SEC_B11_ReplayResponseNoPayload", func(t *testing.T) {
		body := map[string]interface{}{"dlq_topic_id": "smoke.events.dlq"}
		resp := brokerPost(t, srv, "/tools/broker.dlq-replay", "admin", body)
		defer resp.Body.Close()
		var result map[string]interface{}
		_ = json.NewDecoder(resp.Body).Decode(&result)
		if _, exists := result["payload"]; exists {
			t.Error("SEC-B11: replay response must not contain payload")
		}
	})

	t.Run("SEC_B12_EmptyDLQTopicRejected", func(t *testing.T) {
		body := map[string]interface{}{"dlq_topic_id": ""}
		resp := brokerPost(t, srv, "/tools/broker.dlq-replay", "admin", body)
		assertStatus(t, "SEC-B12", resp, http.StatusBadRequest)
	})
}
