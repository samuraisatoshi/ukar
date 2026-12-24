package agentregistry

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/agentregistry"
)

// fakeCommandRunner scripts `claude` CLI behavior so tests never shell out to
// the real binary. It models `claude stop <id>` as actually removing the
// matching entry from the `agents --json` listing — the same behavior
// confirmed empirically against the real CLI (CD-A2A-PROCESS-SUPERVISOR scope
// doc) and what Terminate's live-listing-based lookup depends on.
type fakeCommandRunner struct {
	backgroundOutput string
	entries          []claudeAgentEntry
	stopCalls        []string
	failBackground   bool
	failAgentsJSON   bool
}

func (f *fakeCommandRunner) Run(_ context.Context, _ string, args ...string) (string, error) {
	if len(args) > 0 && args[0] == "--background" {
		if f.failBackground {
			return "", errFake
		}
		return f.backgroundOutput, nil
	}
	if len(args) > 1 && args[0] == "agents" && args[1] == "--json" {
		if f.failAgentsJSON {
			return "", errFake
		}
		b, err := json.Marshal(f.entries)
		if err != nil {
			return "", err
		}
		return string(b), nil
	}
	if len(args) > 0 && args[0] == "stop" {
		f.stopCalls = append(f.stopCalls, args[1])
		kept := f.entries[:0:0]
		for _, e := range f.entries {
			if e.ID != args[1] {
				kept = append(kept, e)
			}
		}
		f.entries = kept
		return "stopped " + args[1], nil
	}
	return "", nil
}

type fakeErr string

func (e fakeErr) Error() string { return string(e) }

const errFake = fakeErr("fake command failure")

func TestClaudeAgentProcessSupervisor_Spawn_ParsesAssignedInstanceID(t *testing.T) {
	const wantSessionID = "1b19334e-032f-4a69-bc5e-c0826858c682"
	runner := &fakeCommandRunner{
		backgroundOutput: "backgrounded · 1b19334e · deploy-agent\n  claude agents  list sessions\n",
		entries: []claudeAgentEntry{
			{ID: "aaaaaaaa", CWD: "/other/workdir", Kind: kindBackground, SessionID: "aaaaaaaa-0000-4000-8000-000000000000", Name: "unrelated"},
			{ID: "1b19334e", CWD: "/repo", Kind: kindBackground, SessionID: wantSessionID, Name: "deploy-agent", State: "idle"},
		},
	}
	s := newClaudeAgentProcessSupervisorForTest("/repo", runner)

	profile := agentregistry.AgentProfile{ID: "deploy-agent", Role: agentregistry.RoleDevOps}
	id, err := s.Spawn(context.Background(), profile)
	if err != nil {
		t.Fatalf("Spawn: %v", err)
	}
	if string(id) != wantSessionID {
		t.Errorf("Spawn: got instance id %q, want %q", id, wantSessionID)
	}
}

func TestClaudeAgentProcessSupervisor_Spawn_IgnoresInteractiveKind(t *testing.T) {
	// Same short id as an interactive (human) session at the same cwd —
	// must not be mistaken for the just-spawned background instance.
	runner := &fakeCommandRunner{
		backgroundOutput: "backgrounded · 1b19334e · deploy-agent\n",
		entries: []claudeAgentEntry{
			{ID: "1b19334e", CWD: "/repo", Kind: "interactive", SessionID: "aaaaaaaa-0000-4000-8000-000000000000"},
		},
	}
	s := newClaudeAgentProcessSupervisorForTest("/repo", runner)

	_, err := s.Spawn(context.Background(), agentregistry.AgentProfile{ID: "deploy-agent", Role: agentregistry.RoleDevOps})
	if err == nil {
		t.Fatal("Spawn: want error when the only matching entry is kind=interactive, got nil")
	}
}

func TestClaudeAgentProcessSupervisor_Spawn_NoMatchingCWD_Errors(t *testing.T) {
	runner := &fakeCommandRunner{
		backgroundOutput: "backgrounded · 1b19334e · deploy-agent\n",
		entries: []claudeAgentEntry{
			// Same short id, but a DIFFERENT cwd — must not be mistaken for ours.
			{ID: "1b19334e", CWD: "/some/other/repo", Kind: kindBackground, SessionID: "1b19334e-032f-4a69-bc5e-c0826858c682"},
		},
	}
	s := newClaudeAgentProcessSupervisorForTest("/repo", runner)

	_, err := s.Spawn(context.Background(), agentregistry.AgentProfile{ID: "deploy-agent", Role: agentregistry.RoleDevOps})
	if err == nil {
		t.Fatal("Spawn: want error when no entry matches both short id and workDir, got nil")
	}
	// The orphaned session must be cleaned up (best-effort stop) even though
	// no InstanceID was ever returned to the caller.
	if len(runner.stopCalls) != 1 || runner.stopCalls[0] != "1b19334e" {
		t.Errorf("Spawn: want a best-effort `claude stop 1b19334e` on the orphan path, got %v", runner.stopCalls)
	}
}

func TestClaudeAgentProcessSupervisor_IsAlive(t *testing.T) {
	const liveID = "1b19334e-032f-4a69-bc5e-c0826858c682"
	runner := &fakeCommandRunner{
		entries: []claudeAgentEntry{
			{ID: "1b19334e", CWD: "/repo", Kind: kindBackground, SessionID: liveID},
		},
	}
	s := newClaudeAgentProcessSupervisorForTest("/repo", runner)

	alive, err := s.IsAlive(context.Background(), agentregistry.InstanceID(liveID))
	if err != nil {
		t.Fatalf("IsAlive: %v", err)
	}
	if !alive {
		t.Error("IsAlive: want true for a background session present in `claude agents --json`")
	}

	alive, err = s.IsAlive(context.Background(), agentregistry.InstanceID("00000000-0000-4000-8000-000000000000"))
	if err != nil {
		t.Fatalf("IsAlive: %v", err)
	}
	if alive {
		t.Error("IsAlive: want false for a session absent from `claude agents --json`")
	}
}

func TestClaudeAgentProcessSupervisor_IsAlive_IgnoresInteractiveKind(t *testing.T) {
	const sessionID = "1b19334e-032f-4a69-bc5e-c0826858c682"
	runner := &fakeCommandRunner{
		entries: []claudeAgentEntry{
			{ID: "1b19334e", CWD: "/repo", Kind: "interactive", SessionID: sessionID},
		},
	}
	s := newClaudeAgentProcessSupervisorForTest("/repo", runner)

	alive, err := s.IsAlive(context.Background(), agentregistry.InstanceID(sessionID))
	if err != nil {
		t.Fatalf("IsAlive: %v", err)
	}
	if alive {
		t.Error("IsAlive: an interactive (human) session must never count as a live managed instance")
	}
}

func TestClaudeAgentProcessSupervisor_Terminate_UnknownID_NoError(t *testing.T) {
	runner := &fakeCommandRunner{}
	s := newClaudeAgentProcessSupervisorForTest("/repo", runner)

	// Nothing in the live listing matches this id — must be a silent no-op
	// (HeartbeatService calls Terminate unconditionally for every DB-tracked
	// instance, most of which no supervisor instance spawned).
	if err := s.Terminate(context.Background(), agentregistry.InstanceID("00000000-0000-4000-8000-000000000000")); err != nil {
		t.Errorf("Terminate on unknown id: want nil, got %v", err)
	}
	if len(runner.stopCalls) != 0 {
		t.Errorf("Terminate on unknown id: want no `claude stop` call, got %v", runner.stopCalls)
	}
}

func TestClaudeAgentProcessSupervisor_Terminate_ResolvesFromLiveListing(t *testing.T) {
	// This id was never spawned by THIS supervisor instance (sessions map is
	// empty) — Terminate must still find and kill it via the live listing,
	// which is the whole point of cross-session kill (any session can kill
	// an instance it didn't itself spawn, including across an ukar-core restart).
	const sessionID = "1b19334e-032f-4a69-bc5e-c0826858c682"
	runner := &fakeCommandRunner{
		entries: []claudeAgentEntry{
			{ID: "1b19334e", CWD: "/repo", Kind: kindBackground, SessionID: sessionID},
		},
	}
	s := newClaudeAgentProcessSupervisorForTest("/repo", runner)

	if err := s.Terminate(context.Background(), agentregistry.InstanceID(sessionID)); err != nil {
		t.Fatalf("Terminate: %v", err)
	}
	if len(runner.stopCalls) != 1 || runner.stopCalls[0] != "1b19334e" {
		t.Errorf("Terminate: want one `claude stop 1b19334e` call, got %v", runner.stopCalls)
	}
}

func TestClaudeAgentProcessSupervisor_Terminate_IdempotentAfterSpawn(t *testing.T) {
	const sessionID = "1b19334e-032f-4a69-bc5e-c0826858c682"
	runner := &fakeCommandRunner{
		backgroundOutput: "backgrounded · 1b19334e · deploy-agent\n",
		entries: []claudeAgentEntry{
			{ID: "1b19334e", CWD: "/repo", Kind: kindBackground, SessionID: sessionID},
		},
	}
	s := newClaudeAgentProcessSupervisorForTest("/repo", runner)
	id, err := s.Spawn(context.Background(), agentregistry.AgentProfile{ID: "deploy-agent", Role: agentregistry.RoleDevOps})
	if err != nil {
		t.Fatalf("Spawn: %v", err)
	}

	if err := s.Terminate(context.Background(), id); err != nil {
		t.Fatalf("first Terminate: %v", err)
	}
	if len(runner.stopCalls) != 1 || runner.stopCalls[0] != "1b19334e" {
		t.Errorf("Terminate: want one `claude stop 1b19334e` call, got %v", runner.stopCalls)
	}

	// Second Terminate: the fake's `stop` already removed the entry from the
	// live listing — must not call `claude stop` again (idempotent).
	if err := s.Terminate(context.Background(), id); err != nil {
		t.Fatalf("second Terminate: %v", err)
	}
	if len(runner.stopCalls) != 1 {
		t.Errorf("second Terminate: want no additional `claude stop` call, got %v", runner.stopCalls)
	}
}

func TestClaudeAgentProcessSupervisor_ListManaged_FiltersByWorkDirAndKind(t *testing.T) {
	runner := &fakeCommandRunner{
		entries: []claudeAgentEntry{
			{ID: "aaaa", CWD: "/repo", Kind: kindBackground, SessionID: "aaaaaaaa-0000-4000-8000-000000000001", Name: "in-scope", State: "idle", Status: "ok"},
			{ID: "bbbb", CWD: "/other/repo", Kind: kindBackground, SessionID: "bbbbbbbb-0000-4000-8000-000000000002", Name: "out-of-scope-cwd"},
			{ID: "cccc", CWD: "/repo", Kind: "interactive", SessionID: "cccccccc-0000-4000-8000-000000000003", Name: "out-of-scope-kind"},
		},
	}
	s := newClaudeAgentProcessSupervisorForTest("/repo", runner)

	managed, err := s.ListManaged(context.Background())
	if err != nil {
		t.Fatalf("ListManaged: %v", err)
	}
	if len(managed) != 1 {
		t.Fatalf("ListManaged: want 1 entry (filtered by workDir + kind), got %d: %+v", len(managed), managed)
	}
	if managed[0].Name != "in-scope" {
		t.Errorf("ListManaged: got name %q, want %q", managed[0].Name, "in-scope")
	}
}

func TestClaudeAgentProcessSupervisor_Spawn_CommandFailure_Errors(t *testing.T) {
	runner := &fakeCommandRunner{failBackground: true}
	s := newClaudeAgentProcessSupervisorForTest("/repo", runner)

	_, err := s.Spawn(context.Background(), agentregistry.AgentProfile{ID: "deploy-agent", Role: agentregistry.RoleDevOps})
	if err == nil {
		t.Fatal("Spawn: want error when the underlying command fails, got nil")
	}
}

// malformedJSONRunner returns garbage instead of valid JSON for `agents
// --json`, simulating a CLI version mismatch or corrupted output.
type malformedJSONRunner struct{}

func (malformedJSONRunner) Run(_ context.Context, _ string, args ...string) (string, error) {
	if len(args) > 1 && args[0] == "agents" && args[1] == "--json" {
		return "not valid json {{{", nil
	}
	return "", nil
}

func TestClaudeAgentProcessSupervisor_ListManaged_MalformedJSON_Errors(t *testing.T) {
	s := newClaudeAgentProcessSupervisorForTest("/repo", malformedJSONRunner{})
	if _, err := s.ListManaged(context.Background()); err == nil {
		t.Fatal("ListManaged: want an error on malformed JSON, got nil")
	}
}

func TestClaudeAgentProcessSupervisor_IsAlive_MalformedJSON_DegradesToFalse(t *testing.T) {
	// IsAlive is on the live agent.status path — malformed/unavailable data
	// must degrade to "not confirmed alive", never propagate as an error.
	s := newClaudeAgentProcessSupervisorForTest("/repo", malformedJSONRunner{})
	alive, err := s.IsAlive(context.Background(), agentregistry.InstanceID("00000000-0000-4000-8000-000000000000"))
	if err != nil {
		t.Fatalf("IsAlive: want nil error even on malformed JSON, got %v", err)
	}
	if alive {
		t.Error("IsAlive: want false when the listing can't be parsed")
	}
}

func TestFilterSensitiveEnv(t *testing.T) {
	in := []string{
		"UKAR_PG_DSN=postgres://user:pass@host/db",
		"UKAR_AGENT_TOKEN=shh",
		"UKAR_API_TOKEN=shh2",
		"AZURE_PAT=shh3",
		"SOME_SECRET_VALUE=shh4",
		"PASSWORD=shh5",
		"PATH=/usr/bin",
		"HOME=/home/user",
		"UKAR_WORKSPACE_ID=UKAR",
	}
	out := filterSensitiveEnv(in)
	want := map[string]bool{"PATH=/usr/bin": true, "HOME=/home/user": true, "UKAR_WORKSPACE_ID=UKAR": true}
	if len(out) != len(want) {
		t.Fatalf("filterSensitiveEnv: got %v, want exactly %v", out, want)
	}
	for _, e := range out {
		if !want[e] {
			t.Errorf("filterSensitiveEnv: unexpected entry survived filtering: %q", e)
		}
	}
}
