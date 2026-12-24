package swarmcli

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"testing"
	"time"

	swarmapp "github.com/samuraisatoshi/ukar/internal/app/swarm"
	"github.com/samuraisatoshi/ukar/internal/domain/swarm"
)

func TestParseStreamLine_AllFormats(t *testing.T) {
	cases := []struct {
		name string
		line string
		kind StreamKind
		want string
	}{
		{"claude progress", `{"type":"assistant","message":{"content":[{"type":"text","text":"editing file"}]}}`, StreamProgress, "editing file"},
		{"claude result", `{"type":"result","result":"all green"}`, StreamResult, "all green"},
		{"grok error", `{"type":"error","message":"boom"}`, StreamError, "boom"},
		{"opencode step", `{"type":"step_finish","part":{"reason":"done"}}`, StreamProgress, "done"},
		{"plain text", "running go test", StreamProgress, "running go test"},
	}
	for _, tc := range cases {
		ev, ok := ParseStreamLine(tc.line)
		if !ok {
			t.Fatalf("%s: expected ok", tc.name)
		}
		if ev.Kind != tc.kind || !strings.Contains(ev.Text, tc.want) {
			t.Fatalf("%s: got %+v, want kind=%s text~%q", tc.name, ev, tc.kind, tc.want)
		}
	}
}

func TestBuildZeroKeyEnv_MagnitudeAndOllama(t *testing.T) {
	cfg := LocalEndpointConfig{
		MagnitudeURL: "http://127.0.0.1:10100/inference/v1",
		OllamaURL:    "http://127.0.0.1:11434",
		CoreURL:      "http://127.0.0.1:6583",
		WorkspaceID:  "ukar-mcp-go",
	}
	tag := swarmapp.SessionTag{RunID: "r1", WorkerID: "w1"}

	claudeMag := BuildZeroKeyEnv(RunnerClaude, "magnitude", cfg, tag, "", nil)
	if claudeMag["ANTHROPIC_BASE_URL"] != "http://127.0.0.1:10100/inference/anthropic" {
		t.Fatalf("claude magnitude base URL=%q", claudeMag["ANTHROPIC_BASE_URL"])
	}
	if claudeMag["ANTHROPIC_API_KEY"] != "" {
		t.Fatalf("expected blank ANTHROPIC_API_KEY, got %q", claudeMag["ANTHROPIC_API_KEY"])
	}
	claudeOl := BuildZeroKeyEnv(RunnerClaude, "ollama", cfg, tag, "", nil)
	if claudeOl["ANTHROPIC_BASE_URL"] != "http://127.0.0.1:11434" || claudeOl["ANTHROPIC_AUTH_TOKEN"] != "ollama" {
		t.Fatalf("unexpected claude ollama env: %+v", claudeOl)
	}
	ocMag := BuildZeroKeyEnv(RunnerOpenCode, "magnitude", cfg, tag, "", nil)
	if ocMag["OPENAI_BASE_URL"] != "http://127.0.0.1:10100/inference/v1" {
		t.Fatalf("unexpected opencode magnitude env: %+v", ocMag)
	}
}

func TestCLIWorkerSessions_StreamAbortAndSemaphore(t *testing.T) {
	em := swarm.NewInMemoryEmitter()
	wid, _ := swarm.NewWorkerID("w1")
	ch, unsub := em.Subscribe(wid)
	defer unsub()

	sem := swarmapp.NewLocalPoolSemaphore(1)
	var capturedArgs []string
	var capturedEnv []string
	cli := NewCLIWorkerSessions(Config{
		Endpoints: LocalEndpointConfig{
			MagnitudeURL: "http://127.0.0.1:10100/inference/v1",
			OllamaURL:    "http://127.0.0.1:11434",
		},
		Emitter:        em,
		Semaphore:      sem,
		WorkerContract: "## Worker Contract",
		CommandFactory: func(ctx context.Context, _ string, args []string, dir string, env []string) *exec.Cmd {
			capturedArgs = append([]string(nil), args...)
			capturedEnv = append([]string(nil), env...)
			script := `printf '{"type":"assistant","text":"working"}\n{"type":"result","result":"ok"}\n'`
			cmd := exec.CommandContext(ctx, "sh", "-c", script)
			cmd.Dir = dir
			cmd.Env = env
			return cmd
		},
	})

	ctx := context.Background()
	sid, err := cli.Create(ctx, swarmapp.OpenSessionRequest{
		Tag:        swarmapp.SessionTag{RunID: "r1", WorkerID: "w1"},
		Directory:  t.TempDir(),
		ProviderID: "magnitude",
		ModelID:    "grok-local",
		Sandbox:    "workspace-write",
		MaxTurns:   12,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if _, err := cli.Prompt(ctx, "r1", sid, "run task"); err != nil {
		t.Fatalf("Prompt: %v", err)
	}
	// While w1 holds the local semaphore (limit=1), w2 must fail with ErrLocalPoolFull or finish quickly.
	end, err := cli.Await(ctx, "r1", sid, 0)
	if err != nil || end.Outcome != swarmapp.OutcomeSucceeded {
		t.Fatalf("Await: end=%+v err=%v", end, err)
	}
	if sem.Active() != 0 {
		t.Fatalf("local semaphore leaked: active=%d", sem.Active())
	}
	select {
	case ev := <-ch:
		if ev.Kind != swarm.EventWorkerProgressed {
			t.Fatalf("unexpected event: %+v", ev)
		}
	case <-time.After(time.Second):
		t.Fatal("expected progress event from CLI stream")
	}
	joined := strings.Join(capturedArgs, " ")
	if !strings.Contains(joined, "--no-subagents") || !strings.Contains(joined, "## Worker Contract") {
		t.Fatalf("missing contract or --no-subagents in args: %s", joined)
	}
	_ = capturedEnv

	// Verify Abort cancels a long-running process and releases the semaphore.
	abortCli := NewCLIWorkerSessions(Config{
		Semaphore: sem,
		CommandFactory: func(ctx context.Context, _ string, _ []string, dir string, env []string) *exec.Cmd {
			cmd := exec.CommandContext(ctx, "sh", "-c", "sleep 30")
			cmd.Dir = dir
			cmd.Env = env
			return cmd
		},
	})
	sAbort, _ := abortCli.Create(ctx, swarmapp.OpenSessionRequest{
		Tag:        swarmapp.SessionTag{RunID: "r2", WorkerID: "w-abort"},
		Directory:  t.TempDir(),
		ProviderID: "ollama",
	})
	if _, err := abortCli.Prompt(ctx, "r2", sAbort, "hang"); err != nil {
		t.Fatalf("Prompt abort: %v", err)
	}
	sBlock, _ := abortCli.Create(ctx, swarmapp.OpenSessionRequest{
		Tag:        swarmapp.SessionTag{RunID: "r2", WorkerID: "w-block"},
		Directory:  t.TempDir(),
		ProviderID: "ollama",
	})
	if _, err := abortCli.Prompt(ctx, "r2", sBlock, "blocked"); !errors.Is(err, swarm.ErrLocalPoolFull) {
		t.Fatalf("want ErrLocalPoolFull while w-abort holds slot, got %v", err)
	}
	_ = abortCli.Abort(ctx, "r2", sAbort)
	aEnd, err := abortCli.Await(ctx, "r2", sAbort, 0)
	if err != nil || aEnd.Outcome != swarmapp.OutcomeInterrupted {
		t.Fatalf("Abort Await: end=%+v err=%v", aEnd, err)
	}
	if sem.Active() != 0 {
		t.Fatalf("semaphore leaked after abort: active=%d", sem.Active())
	}
}
