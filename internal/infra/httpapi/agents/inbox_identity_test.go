package agentshttp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	appregistry "github.com/samuraisatoshi/ukar/internal/app/agentregistry"
	"github.com/samuraisatoshi/ukar/internal/domain/agentregistry"
)

// fakeInbox is an in-memory InboxPort (+ pendingCounter) for handler tests.
type fakeInbox struct {
	byInstance map[agentregistry.InstanceID][]agentregistry.InboxMessage
}

func newFakeInbox() *fakeInbox {
	return &fakeInbox{byInstance: map[agentregistry.InstanceID][]agentregistry.InboxMessage{}}
}

func (f *fakeInbox) Append(_ context.Context, id agentregistry.InstanceID, seq uint64, payload string, _ []byte) error {
	f.byInstance[id] = append(f.byInstance[id], agentregistry.InboxMessage{Seq: int64(seq), Payload: payload})
	return nil
}

func (f *fakeInbox) DrainPending(_ context.Context, id agentregistry.InstanceID) ([]agentregistry.InboxMessage, error) {
	msgs := f.byInstance[id]
	f.byInstance[id] = nil
	return msgs, nil
}

func (f *fakeInbox) CountPending(_ context.Context, id agentregistry.InstanceID) (int, error) {
	return len(f.byInstance[id]), nil
}

// CD-1278 AC2: a message delivered to a fixed identity's durable inbox is drained
// by that identity's session even AFTER a restart (new session_id) — the backlog
// is not orphaned.
func TestInboxDrain_IdentityBacklogSurvivesRestart(t *testing.T) {
	inbox := newFakeInbox()
	roster := appregistry.NewSessionRoster(0)

	// The message was delivered to the durable identity inbox (as handleSend now
	// routes fixed identities).
	idAddr := appregistry.IdentityInboxAddr("BACK-END", "go-workers")
	_ = inbox.Append(context.Background(), idAddr, 1, "coordination answer", nil)

	// Recipient restarts: a NEW session_id takes over the same durable identity.
	roster.Announce(appregistry.RosterEntry{SessionID: "sessB-new", WorkspaceID: "BACK-END", Alias: "go-workers", Kind: appregistry.KindFixed})

	h := NewAgentInboxHandlers(inbox).WithIdentityResolver(roster)

	body := strings.NewReader(`{"agent_id":"sessB-new"}`)
	req := httptest.NewRequest(http.MethodPost, "/tools/agent.inbox-drain", body)
	rr := httptest.NewRecorder()
	h.handleDrain(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("drain status = %d (%s)", rr.Code, rr.Body.String())
	}
	var resp agentInboxDrainResp
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.Count != 1 || len(resp.Messages) != 1 || resp.Messages[0].Payload != "coordination answer" {
		t.Fatalf("restarted session must recover the identity backlog, got %+v", resp)
	}
}

// CD-1278 AC3: a transient/unknown session (no fixed identity) drains only its own
// instance address — compat with the pre-CD-1278 behavior.
func TestInboxDrain_NonFixedUsesInstanceOnly(t *testing.T) {
	inbox := newFakeInbox()
	roster := appregistry.NewSessionRoster(0)
	h := NewAgentInboxHandlers(inbox).WithIdentityResolver(roster)

	// Message only in the session-derived instance address.
	_ = inbox.Append(context.Background(), deriveInstance("loner"), 1, "hi", nil)

	body := strings.NewReader(`{"agent_id":"loner"}`)
	req := httptest.NewRequest(http.MethodPost, "/tools/agent.inbox-drain", body)
	rr := httptest.NewRecorder()
	h.handleDrain(rr, req)

	var resp agentInboxDrainResp
	_ = json.Unmarshal(rr.Body.Bytes(), &resp)
	if resp.Count != 1 || resp.Messages[0].Payload != "hi" {
		t.Fatalf("non-fixed session must drain its own instance, got %+v", resp)
	}
}

// CD-1278 AC4: inbox-status reports pending per identity (the sender's delivery
// ACK signal) and drops to 0 after the recipient drains.
func TestInboxStatus_PendingByIdentity(t *testing.T) {
	inbox := newFakeInbox()
	roster := appregistry.NewSessionRoster(0)
	roster.Announce(appregistry.RosterEntry{SessionID: "sessB", WorkspaceID: "BACK-END", Alias: "go-workers", Kind: appregistry.KindFixed})
	h := NewAgentInboxHandlers(inbox).WithIdentityResolver(roster)

	_ = inbox.Append(context.Background(), appregistry.IdentityInboxAddr("BACK-END", "go-workers"), 1, "m", nil)

	status := func() int {
		body := strings.NewReader(`{"workspace_id":"BACK-END","alias":"go-workers"}`)
		req := httptest.NewRequest(http.MethodPost, "/tools/agent.inbox-status", body)
		rr := httptest.NewRecorder()
		h.handleStatus(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("status code = %d (%s)", rr.Code, rr.Body.String())
		}
		var s agentInboxStatusResp
		_ = json.Unmarshal(rr.Body.Bytes(), &s)
		return s.Pending
	}

	if got := status(); got != 1 {
		t.Fatalf("pending before drain = %d, want 1", got)
	}
	// Recipient drains.
	drainBody := strings.NewReader(`{"workspace_id":"BACK-END","alias":"go-workers"}`)
	drainReq := httptest.NewRequest(http.MethodPost, "/tools/agent.inbox-drain", drainBody)
	h.handleDrain(httptest.NewRecorder(), drainReq)

	if got := status(); got != 0 {
		t.Fatalf("pending after drain = %d, want 0 (delivery confirmed)", got)
	}
}
