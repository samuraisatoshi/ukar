package swarmremote

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	rbacapp "github.com/samuraisatoshi/ukar/internal/app/rbac"
	swarmapp "github.com/samuraisatoshi/ukar/internal/app/swarm"
	"github.com/samuraisatoshi/ukar/internal/domain/rbac"
	"github.com/samuraisatoshi/ukar/internal/domain/swarm"
)

type fakeCloudClient struct {
	mu          sync.Mutex
	dispatched  []DispatchRequest
	polls       int
	aborted     bool
	loseOnSend  bool
	agentID     string
	savedTitle  string
	abortResult bool
}

func (f *fakeCloudClient) Dispatch(_ context.Context, req DispatchRequest) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.dispatched = append(f.dispatched, req)
	f.agentID = "cloud-1"
	f.savedTitle = req.Title
	if f.loseOnSend {
		return "", &swarmapp.LostAnswerError{Op: "grok.cloud.send", Err: errors.New("eof")}
	}
	return f.agentID, nil
}

func (f *fakeCloudClient) Status(_ context.Context, id string) (CloudAgentStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.polls++
	if f.aborted || f.abortResult {
		return CloudAgentStatus{ID: id, State: "interrupted"}, nil
	}
	if f.polls == 1 {
		return CloudAgentStatus{ID: id, State: "running", PRURL: "https://example.com/pr/42"}, nil
	}
	return CloudAgentStatus{ID: id, State: "succeeded", PRURL: "https://example.com/pr/42"}, nil
}

func (f *fakeCloudClient) Transcript(_ context.Context, _ string) ([]string, error) {
	return []string{"cloning branch", "tests passed"}, nil
}

func (f *fakeCloudClient) Abort(_ context.Context, _ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.aborted = true
	return nil
}

func (f *fakeCloudClient) List(_ context.Context) ([]CloudAgentStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.agentID == "" {
		return nil, nil
	}
	return []CloudAgentStatus{{ID: f.agentID, Title: f.savedTitle, State: "running"}}, nil
}

func TestRemoteWorkerSessions_BranchIsolationTranscriptAndAtomicRevoke(t *testing.T) {
	tokens := rbacapp.NewBotTokenService(nil)
	cloud := &fakeCloudClient{}
	em := swarm.NewInMemoryEmitter()
	wid, _ := swarm.NewWorkerID("w-cloud-1")
	ch, unsub := em.Subscribe(wid)
	defer unsub()

	rs := NewRemoteWorkerSessions(Config{
		Client:         cloud,
		Tokens:         tokens,
		Emitter:        em,
		GatewayURL:     "https://ukar.local",
		WorkspaceID:    "ukar-mcp-go",
		WorkerContract: "## Worker Contract",
		PollInterval:   15 * time.Millisecond,
	})

	ctx := context.Background()
	// Reject protected branch main.
	if _, err := rs.Create(ctx, swarmapp.OpenSessionRequest{
		Tag: swarmapp.SessionTag{RunID: "r1", WorkerID: "w-bad"},
		Env: map[string]string{"UKAR_BRANCH": "main"},
	}); err == nil {
		t.Fatal("expected protected branch main to be rejected")
	}

	sid, err := rs.Create(ctx, swarmapp.OpenSessionRequest{
		Tag:       swarmapp.SessionTag{RunID: "r1", WorkerID: "w-cloud-1"},
		Directory: "/tmp/wt",
		Env:       map[string]string{"UKAR_CARD_TASK_ID": "CD-SWARM-13-T01"},
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if _, err := rs.Prompt(ctx, "r1", sid, "implement feature"); err != nil {
		t.Fatalf("Prompt: %v", err)
	}

	// Capture issued token from dispatch env and verify it is active while running.
	cloud.mu.Lock()
	issuedRaw := cloud.dispatched[0].Env["UKAR_BOT_TOKEN"]
	branch := cloud.dispatched[0].Branch
	prompt := cloud.dispatched[0].Prompt
	cloud.mu.Unlock()
	if branch != "ukar/r1/w-cloud-1" {
		t.Fatalf("expected derived isolated branch, got %q", branch)
	}
	if !strings.HasPrefix(prompt, "## Worker Contract") {
		t.Fatalf("missing WorkerContract prefix: %q", prompt)
	}
	if _, err := tokens.Authorize(issuedRaw, rbac.ScopedAccessRequest{
		WorkspaceID: "ukar-mcp-go", CardTaskID: "CD-SWARM-13-T01", ToolName: "cardtask.update",
	}); err != nil {
		t.Fatalf("expected active scoped token during run, got %v", err)
	}

	end, err := rs.Await(ctx, "r1", sid, 0)
	if err != nil || end.Outcome != swarmapp.OutcomeSucceeded {
		t.Fatalf("Await: end=%+v err=%v", end, err)
	}
	// Token MUST be revoked atomically once Await finishes.
	if _, err := tokens.Authorize(issuedRaw, rbac.ScopedAccessRequest{
		WorkspaceID: "ukar-mcp-go", CardTaskID: "CD-SWARM-13-T01", ToolName: "cardtask.update",
	}); !errors.Is(err, rbac.ErrRevokedBotToken) {
		t.Fatalf("expected ErrRevokedBotToken after completion, got %v", err)
	}

	// Confirm transcript / PR events streamed to SSE emitter.
	sawPR := false
	for i := 0; i < 3; i++ {
		select {
		case ev := <-ch:
			if strings.Contains(ev.Activity.Tail, "PR:") {
				sawPR = true
			}
		case <-time.After(time.Second):
		}
	}
	if !sawPR {
		t.Fatal("expected PR link streamed as EventWorkerProgressed")
	}

	// Abort & lost-answer reconciliation check.
	cloud.mu.Lock()
	cloud.loseOnSend = true
	cloud.mu.Unlock()
	lostTag := swarmapp.SessionTag{RunID: "r2", WorkerID: "w-lost"}
	sidLost, _ := rs.Create(ctx, swarmapp.OpenSessionRequest{Tag: lostTag})
	if _, err := rs.Prompt(ctx, "r2", sidLost, "work"); !errors.Is(err, swarmapp.ErrSessionAnswerLost) {
		t.Fatalf("want ErrSessionAnswerLost, got %v", err)
	}
	found, err := rs.Find(ctx, "r2", lostTag)
	if err != nil || len(found) != 1 || found[0] != "cloud-1" {
		t.Fatalf("Find lost cloud session: found=%v err=%v", found, err)
	}
}

func TestGenerateAutomationYAML_ScopedAndNoSecrets(t *testing.T) {
	yml, err := GenerateAutomationYAML(AutomationSpecConfig{
		DeployKey:   "ukar-triage",
		WorkspaceID: "ukar-mcp-go",
		WorkerID:    "w-auto-1",
		CardTaskID:  "CD-SWARM-13-T02",
		GatewayURL:  "https://ukar.example.internal",
		Prompt:      "triage backlog",
	})
	if err != nil {
		t.Fatalf("GenerateAutomationYAML: %v", err)
	}
	if !strings.Contains(yml, "${UKAR_BOT_TOKEN}") || !strings.Contains(yml, "/mcp/v1/stream") {
		t.Fatalf("missing token ref or gateway URL:\n%s", yml)
	}
	if strings.Contains(yml, "UKAR_WORKSPACE_ID") || strings.Contains(yml, "ukar_bot_") {
		t.Fatalf("unexpected global pin or raw secret:\n%s", yml)
	}
	if _, err := GenerateAutomationYAML(AutomationSpecConfig{
		DeployKey: "k", WorkspaceID: "ws", WorkerID: "w", GatewayURL: "https://x", Branch: "main",
	}); err == nil {
		t.Fatal("expected protected branch rejection")
	}
}
