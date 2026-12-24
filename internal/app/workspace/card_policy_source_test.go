package workspace_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"testing"

	appworkspace "github.com/samuraisatoshi/ukar/internal/app/workspace"
	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

func TestCardPolicySourceFor_ReadsTheStoredPolicy(t *testing.T) {
	repo := newGetInfoRepo(t, "WS-OLD", "/old") // a record from before the setting: no key
	src := appworkspace.CardPolicySourceFor(repo)
	ctx := context.Background()

	if got := src(ctx, "WS-OLD"); got != workspace.CardPolicyV1 {
		t.Fatalf("a record with no key = %q, want v1", got)
	}
	if err := stored(t, repo, "WS-OLD").SetCardPolicy(workspace.CardPolicyV2); err != nil {
		t.Fatal(err)
	}
	if got := src(ctx, "WS-OLD"); got != workspace.CardPolicyV2 {
		t.Fatalf("a v2 record = %q, want v2", got)
	}
	if err := stored(t, repo, "WS-OLD").SetCardPolicy(workspace.CardPolicyV1); err != nil {
		t.Fatal(err)
	}
	if got := src(ctx, "WS-OLD"); got != workspace.CardPolicyV1 {
		t.Fatalf("a v1 record = %q, want v1: the source must read the record on each call", got)
	}
}

func TestCardPolicySourceFor_AWorkspaceThatIsNotFoundOrAnEmptyIDIsV1(t *testing.T) {
	src := appworkspace.CardPolicySourceFor(newGetInfoRepo(t, "WS-X", "/x"))
	for _, id := range []string{"WS-NONE", ""} {
		if got := src(context.Background(), id); got != workspace.CardPolicyV1 {
			t.Fatalf("id %q = %q, want v1", id, got)
		}
	}
	if got := appworkspace.CardPolicySourceFor(nil)(context.Background(), "WS-X"); got != workspace.CardPolicyV1 {
		t.Fatalf("a nil repository = %q, want v1", got)
	}
}

func TestCardPolicySourceFor_AReadErrorIsV1AndIsLogged(t *testing.T) {
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	defer slog.SetDefault(prev)

	src := appworkspace.CardPolicySourceFor(downRepo{newGetInfoRepo(t, "WS-X", "/x")})
	if got := src(context.Background(), "WS-X"); got != workspace.CardPolicyV1 {
		t.Fatalf("a read error = %q, want v1: a database fault must not move a workspace to the new rules", got)
	}
	if out := buf.String(); !bytes.Contains([]byte(out), []byte("db is down")) || !bytes.Contains([]byte(out), []byte("WS-X")) {
		t.Fatalf("the read error was not logged with its cause and the workspace: %q", out)
	}
}

func TestCardPolicySourceFor_AWorkspaceThatIsNotFoundIsNotLogged(t *testing.T) {
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	defer slog.SetDefault(prev)

	src := appworkspace.CardPolicySourceFor(newGetInfoRepo(t, "WS-X", "/x"))
	_ = src(context.Background(), "WS-NONE")
	if buf.Len() != 0 {
		t.Fatalf("an unknown workspace is a normal case, but it was logged: %q", buf.String())
	}
}

func TestCardPolicyV2Check_IsTrueOnlyUnderV2(t *testing.T) {
	repo := newGetInfoRepo(t, "WS-CHK", "/chk")
	svc := appworkspace.NewWorkspaceService(repo, nil)
	check := appworkspace.CardPolicyV2Check(appworkspace.CardPolicySourceFor(repo), "WS-CHK")
	ctx := context.Background()

	if check(ctx) {
		t.Fatal("a workspace with no key is v1: the check must be false")
	}
	for _, step := range []struct {
		set  workspace.CardPolicy
		want bool
	}{{workspace.CardPolicyV2, true}, {workspace.CardPolicyV1, false}, {workspace.CardPolicyV2, true}} {
		if _, err := svc.SetCardPolicy(ctx, "WS-CHK", step.set); err != nil {
			t.Fatal(err)
		}
		if got := check(ctx); got != step.want {
			t.Fatalf("after set %q the check = %v, want %v", step.set, got, step.want)
		}
	}
	if appworkspace.CardPolicyV2Check(nil, "WS-CHK")(ctx) {
		t.Fatal("a nil source is v1: the check must be false")
	}
}

func TestCardPolicy_ANewWorkspaceIsV2AndAnOldOneStaysV1ThroughTheSource(t *testing.T) {
	repo := newGetInfoRepo(t, "WS-OLD", "/old")
	svc := appworkspace.NewWorkspaceService(repo, nil)
	src := appworkspace.CardPolicySourceFor(repo)
	ctx := context.Background()

	if _, err := svc.Register(ctx, "WS-NEW", "new", "/new"); err != nil {
		t.Fatal(err)
	}
	if src(ctx, "WS-NEW") != workspace.CardPolicyV2 {
		t.Fatal("a new workspace must be v2 through the source")
	}
	if _, err := svc.Register(ctx, "WS-OLD", "old", "/old"); err != nil { // a second registration
		t.Fatal(err)
	}
	if src(ctx, "WS-OLD") != workspace.CardPolicyV1 {
		t.Fatal("a second registration must not move an old workspace to v2")
	}
	if _, err := svc.SetCardPolicy(ctx, "WS-NONE", workspace.CardPolicyV2); !errors.Is(err, workspace.ErrNotFound) {
		t.Fatalf("an unknown workspace must be not found, got %v", err)
	}
}
