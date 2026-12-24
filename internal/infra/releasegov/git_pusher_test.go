package releasegovinfra

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	releasegovapp "github.com/samuraisatoshi/ukar/internal/app/releasegov"
	"github.com/samuraisatoshi/ukar/internal/domain/releasegov"
)

func TestServicePushBareRemote(t *testing.T) {
	bare := t.TempDir()
	work := t.TempDir()
	runGit(t, bare, "init", "--bare", "-b", "main")
	runGit(t, work, "init", "-b", "main")
	runGit(t, work, "config", "user.email", "test@example.com")
	runGit(t, work, "config", "user.name", "Test")
	runGit(t, work, "remote", "add", "origin", bare)

	if err := os.WriteFile(filepath.Join(work, "README.md"), []byte("clean\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, work, "add", "README.md")
	runGit(t, work, "commit", "-m", "initial")

	svc, err := releasegovapp.NewService(releasegovapp.Deps{
		Inspector:  NewGitInspector(func(_ context.Context, _ string) (string, error) { return work, nil }),
		Parser:     YAMLPolicyParser{},
		SecSurface: stubSec{},
		Receipts:   NewMemoryReceiptStore(),
		Pusher:     GitPusher{},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Dry run succeeds without updating bare remote.
	dry, err := svc.Push(context.Background(), releasegovapp.PushRequest{WorkspaceID: "demo", DryRun: true})
	if err != nil || !dry.OK || !dry.DryRun {
		t.Fatalf("dry run failed: %+v %v", dry, err)
	}
	if refs := strings.TrimSpace(runGit(t, bare, "for-each-ref")); refs != "" {
		t.Fatalf("dry run must not push refs, got %q", refs)
	}

	// Real push succeeds on clean commit and updates bare remote.
	real, err := svc.Push(context.Background(), releasegovapp.PushRequest{WorkspaceID: "demo"})
	if err != nil || !real.OK || real.ReceiptHash == "" {
		t.Fatalf("real push failed: %+v %v", real, err)
	}
	remoteHead := strings.TrimSpace(runGit(t, bare, "rev-parse", "main"))
	localHead := strings.TrimSpace(runGit(t, work, "rev-parse", "HEAD"))
	if remoteHead != localHead {
		t.Fatalf("remote=%s != local=%s", remoteHead, localHead)
	}

	// Commit with secret is blocked and bare remote stays at previous commit.
	fakeTok := "AKIA" + "9876543210ZYXWVU"
	if err := os.WriteFile(filepath.Join(work, "bad.txt"), []byte(fakeTok+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, work, "add", "bad.txt")
	runGit(t, work, "commit", "-m", "bad")
	if _, err := svc.Push(context.Background(), releasegovapp.PushRequest{WorkspaceID: "demo"}); !errors.Is(err, releasegov.ErrPreflightBlocked) {
		t.Fatalf("expected ErrPreflightBlocked, got %v", err)
	}
	if after := strings.TrimSpace(runGit(t, bare, "rev-parse", "main")); after != localHead {
		t.Fatalf("blocked push modified remote: %s != %s", after, localHead)
	}

	// Refspec force (+main) and delete (:main) syntax must be rejected.
	for _, refspec := range []string{"+main", "+HEAD:main", ":main"} {
		if _, err := svc.Push(context.Background(), releasegovapp.PushRequest{WorkspaceID: "demo", Branch: refspec}); !errors.Is(err, releasegov.ErrInvalidInput) {
			t.Fatalf("refspec %q must fail with ErrInvalidInput, got %v", refspec, err)
		}
	}
	if after := strings.TrimSpace(runGit(t, bare, "rev-parse", "main")); after != localHead {
		t.Fatalf("refspec push modified remote: %s != %s", after, localHead)
	}
}
