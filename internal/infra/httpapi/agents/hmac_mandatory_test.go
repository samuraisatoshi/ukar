package agentshttp_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	appregistry "github.com/samuraisatoshi/ukar/internal/app/agentregistry"
	agentshttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/agents"
)

const hmacTestToken = "test-api-token-cd920"

func newSessionSrvWithToken(t *testing.T, apiToken string) *httptest.Server {
	t.Helper()
	profiles := newFakePR()
	instances := newFakeInstanceRepo()
	handoffs := newFakeHandoffRepo()
	clk := sessionClock{}
	cb := appregistry.NewCircuitBreakerService(clk)
	cache := appregistry.NewInMemoryRoutingCache()
	svc := appregistry.NewAgentSchedulerService(
		instances, handoffs,
		appregistry.NopAgentSessionPort{},
		appregistry.NopAgentProcessSupervisor{},
		appregistry.NopAgentDeliveryPort{},
		clk,
	)
	regSvc := appregistry.NewAgentRegistryService(profiles, &fakeAuditRepo255{}, fakeClock255{})
	h := agentshttp.NewAgentSessionHandlers(svc, regSvc, cb, cache, clk, nil, appregistry.NopAgentDeliveryPort{}, apiToken)
	mux := http.NewServeMux()
	h.Register(mux)
	return httptest.NewServer(mux)
}

func validEnvelope(payload, senderSession, apiToken string) map[string]any {
	// CD-982: sign over canonical digest (not just payload).
	env := &appregistry.MessageEnvelope{
		SenderSession:   senderSession,
		SenderWorkspace: "ws-test",
		MessageType:     "data",
		Scope:           "intra",
		Payload:         payload,
	}
	sig := appregistry.HMACForSession(senderSession, apiToken, env.SigningCanonical())
	// CD-998: use a UUID-format agent_id so the handler treats it as a session_id
	// (direct fallback) rather than an alias that requires roster/aliasCache resolution.
	return map[string]any{
		"agent_id": "11111111-2222-3333-4444-555555555555",
		"envelope": map[string]any{
			"sender_session":   senderSession,
			"sender_workspace": "ws-test",
			"message_type":     "data",
			"scope":            "intra",
			"payload":          payload,
			"sent_at":          time.Now().UTC().Format(time.RFC3339),
			"signature":        sig,
		},
	}
}

func envelopeWithoutSignature(payload string) map[string]any {
	// CD-998: use a UUID-format agent_id (session_id direct delivery path).
	return map[string]any{
		"agent_id": "11111111-2222-3333-4444-555555555555",
		"envelope": map[string]any{
			"sender_session":   "sess-abc",
			"sender_workspace": "ws-test",
			"message_type":     "data",
			"scope":            "intra",
			"payload":          payload,
			"sent_at":          time.Now().UTC().Format(time.RFC3339),
		},
	}
}

// CD-981: token configurado + sem signature → 401 (enforcement automático).
func TestHMACMandatory_NoSignature_Returns401(t *testing.T) {
	srv := newSessionSrvWithToken(t, hmacTestToken)
	defer srv.Close()

	resp := postJSON(t, srv, "/tools/agent.send", envelopeWithoutSignature("hello"))
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("CD-981: want 401, got %d", resp.StatusCode)
	}

	var body map[string]any
	json.NewDecoder(resp.Body).Decode(&body)
	if msg, _ := body["error"].(string); msg == "" {
		t.Error("CD-981: want non-empty error message in response body")
	}
}

// CD-981: token configurado + assinatura válida + sender no roster → 200.
func TestHMACMandatory_WithValidSignature_Returns200(t *testing.T) {
	// CD-983: when hmacRequired=true, roster is mandatory — seed the sender.
	srv := newSecureSessionSrvSeeded(t, hmacTestToken, []string{"sess-sender"})
	defer srv.Close()

	body := validEnvelope("hello", "sess-sender", hmacTestToken)
	resp := postJSON(t, srv, "/tools/agent.send", body)
	if resp.StatusCode != http.StatusOK {
		t.Errorf("CD-981: valid signature: want 200, got %d", resp.StatusCode)
	}
}

// CD-981 backward-compat: sem token configurado + sem signature → 200 (pass-through).
func TestHMACOptIn_NoToken_DefaultAllows200(t *testing.T) {
	srv := newSessionSrvWithToken(t, "") // token vazio = sem enforcement
	defer srv.Close()

	resp := postJSON(t, srv, "/tools/agent.send", envelopeWithoutSignature("hello"))
	if resp.StatusCode != http.StatusOK {
		t.Errorf("CD-981 backward-compat: want 200 without token, got %d", resp.StatusCode)
	}
}

// newSecureSessionSrvSeeded creates a test server with token enforcement and a pre-seeded roster.
func newSecureSessionSrvSeeded(t *testing.T, apiToken string, registeredSessions []string) *httptest.Server {
	t.Helper()
	roster := appregistry.NewSessionRoster(0)
	for _, sid := range registeredSessions {
		roster.Announce(appregistry.RosterEntry{SessionID: sid, InstanceID: sid + "-inst"})
	}
	profiles := newFakePR()
	instances := newFakeInstanceRepo()
	handoffs := newFakeHandoffRepo()
	clk := sessionClock{}
	cb := appregistry.NewCircuitBreakerService(clk)
	cache := appregistry.NewInMemoryRoutingCache()
	svc := appregistry.NewAgentSchedulerService(
		instances, handoffs,
		appregistry.NopAgentSessionPort{},
		appregistry.NopAgentProcessSupervisor{},
		appregistry.NopAgentDeliveryPort{},
		clk,
	)
	regSvc := appregistry.NewAgentRegistryService(profiles, &fakeAuditRepo255{}, fakeClock255{})
	h := agentshttp.NewAgentSessionHandlers(svc, regSvc, cb, cache, clk, roster, appregistry.NopAgentDeliveryPort{}, apiToken)
	mux := http.NewServeMux()
	h.Register(mux)
	return httptest.NewServer(mux)
}

// CD-983: sender registrado no roster com HMAC válido → 200.
func TestRosterValidation_SenderInRoster_Returns200(t *testing.T) {
	const sess = "sess-registered"
	srv := newSecureSessionSrvSeeded(t, hmacTestToken, []string{sess})
	defer srv.Close()

	body := validEnvelope("hello", sess, hmacTestToken)
	resp := postJSON(t, srv, "/tools/agent.send", body)
	if resp.StatusCode != http.StatusOK {
		t.Errorf("CD-983: registered sender: want 200, got %d", resp.StatusCode)
	}
}

// CD-983: sender ausente do roster com HMAC válido → 403.
func TestRosterValidation_SenderNotInRoster_Returns403(t *testing.T) {
	srv := newSecureSessionSrvSeeded(t, hmacTestToken, []string{"sess-other"})
	defer srv.Close()

	body := validEnvelope("hello", "sess-unknown", hmacTestToken)
	resp := postJSON(t, srv, "/tools/agent.send", body)
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("CD-983: unknown sender: want 403, got %d", resp.StatusCode)
	}
}

// CD-983: senderSession vazio com token configurado → 400.
// The envelope is validly signed (HMAC over canonical with empty sender_session) so the
// signature check passes; the roster enforcement then rejects the empty session.
func TestRosterValidation_EmptySenderSession_Returns400(t *testing.T) {
	srv := newSecureSessionSrvSeeded(t, hmacTestToken, nil)
	defer srv.Close()

	// Sign over canonical with empty sender_session so VerifyEnvelopeHMAC passes.
	env := &appregistry.MessageEnvelope{
		SenderSession:   "",
		SenderWorkspace: "ws-test",
		MessageType:     "data",
		Scope:           "intra",
		Payload:         "hello",
	}
	sig := appregistry.HMACForSession("", hmacTestToken, env.SigningCanonical())
	body := map[string]any{
		"agent_id": "some-target",
		"envelope": map[string]any{
			"sender_session":   "",
			"sender_workspace": "ws-test",
			"message_type":     "data",
			"scope":            "intra",
			"payload":          "hello",
			"sent_at":          time.Now().UTC().Format(time.RFC3339),
			"signature":        sig,
		},
	}
	resp := postJSON(t, srv, "/tools/agent.send", body)
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("CD-983: empty sender_session: want 400, got %d", resp.StatusCode)
	}
}

// CD-983: roster == nil && hmacRequired == true → 503.
func TestRosterValidation_RosterNil_HmacRequired_Returns503(t *testing.T) {
	// newSessionSrvWithToken passes nil roster; token configured → hmacRequired=true.
	srv := newSessionSrvWithToken(t, hmacTestToken)
	defer srv.Close()

	env := &appregistry.MessageEnvelope{
		SenderSession:   "sess-x",
		SenderWorkspace: "ws-test",
		MessageType:     "data",
		Scope:           "intra",
		Payload:         "hello",
	}
	sig := appregistry.HMACForSession("sess-x", hmacTestToken, env.SigningCanonical())
	body := map[string]any{
		"agent_id": "some-target",
		"envelope": map[string]any{
			"sender_session":   "sess-x",
			"sender_workspace": "ws-test",
			"message_type":     "data",
			"scope":            "intra",
			"payload":          "hello",
			"sent_at":          time.Now().UTC().Format(time.RFC3339),
			"signature":        sig,
		},
	}
	resp := postJSON(t, srv, "/tools/agent.send", body)
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("CD-983: nil roster + hmacRequired: want 503, got %d", resp.StatusCode)
	}
}

// CD-984: adulteração de artifacts pós-assinatura → 401.
func TestTampering_ArtifactsTampered_Returns401(t *testing.T) {
	const sess = "sess-tamper"
	srv := newSecureSessionSrvSeeded(t, hmacTestToken, []string{sess})
	defer srv.Close()

	// Sign a clean envelope (no artifacts).
	body := validEnvelope("payload", sess, hmacTestToken)
	// Tamper: inject artifacts after signing — signature no longer covers them.
	body["envelope"].(map[string]any)["artifacts"] = []string{"vault://evil-ws/KB/injected.md"}

	resp := postJSON(t, srv, "/tools/agent.send", body)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("CD-984: tampered artifacts: want 401, got %d", resp.StatusCode)
	}
}

// CD-984: adulteração de board_context.card_id pós-assinatura → 401.
func TestTampering_BoardContextTampered_Returns401(t *testing.T) {
	const sess = "sess-tamper2"
	srv := newSecureSessionSrvSeeded(t, hmacTestToken, []string{sess})
	defer srv.Close()

	// Sign a clean envelope (no board_context).
	body := validEnvelope("payload", sess, hmacTestToken)
	// Tamper: inject board_context after signing — signature no longer covers it.
	body["envelope"].(map[string]any)["board_context"] = map[string]any{"card_id": "CD-EVIL"}

	resp := postJSON(t, srv, "/tools/agent.send", body)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("CD-984: tampered board_context: want 401, got %d", resp.StatusCode)
	}
}

// CD-983 backward-compat: sem token + roster nil → 200 (roster check é opcional).
func TestRosterValidation_NoToken_SkipsRosterEnforcement_Returns200(t *testing.T) {
	// newSessionSrvWithToken passes nil roster — without token, roster check is skipped entirely.
	srv := newSessionSrvWithToken(t, "")
	defer srv.Close()

	resp := postJSON(t, srv, "/tools/agent.send", envelopeWithoutSignature("hello"))
	if resp.StatusCode != http.StatusOK {
		t.Errorf("CD-983 backward-compat: want 200 without token, got %d", resp.StatusCode)
	}
}
