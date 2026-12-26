package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	wsdomain "github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

type stubWSRootReader struct {
	dir     string
	gitRoot string
}

func (s stubWSRootReader) FindByID(context.Context, string) (*wsdomain.Workspace, error) {
	return &wsdomain.Workspace{ID: wsdomain.MustWorkspaceID("ws"), Directory: s.dir, GitRoot: s.gitRoot}, nil
}

func TestHashWorkspaceFile_ValidMissingTraversalAndSymlinkEscape(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	specDir := filepath.Join(root, "spec")
	if err := os.MkdirAll(specDir, 0o755); err != nil {
		t.Fatal(err)
	}
	content := []byte("module test")
	if err := os.WriteFile(filepath.Join(specDir, "a.spock"), content, 0o600); err != nil {
		t.Fatal(err)
	}
	secretPath := filepath.Join(outside, "secret.txt")
	if err := os.WriteFile(secretPath, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secretPath, filepath.Join(root, "escape.md")); err != nil {
		t.Fatal(err)
	}

	adapter := newPgOntologyEdgeEvidenceAdapter(nil, stubWSRootReader{dir: root})
	sum := sha256.Sum256(content)
	wantHash := hex.EncodeToString(sum[:])

	gotHash, exists, err := adapter.HashWorkspaceFile(context.Background(), "ws", "spec/a.spock")
	if err != nil || !exists || gotHash != wantHash {
		t.Fatalf("valid file: hash=%q exists=%v err=%v, want %q/true/nil", gotHash, exists, err, wantHash)
	}
	if _, exists, err := adapter.HashWorkspaceFile(context.Background(), "ws", "spec/missing.spock"); err != nil || exists {
		t.Fatalf("missing file: exists=%v err=%v, want false/nil", exists, err)
	}
	for _, bad := range []string{"../secret.txt", "/etc/passwd", "escape.md"} {
		if _, _, err := adapter.HashWorkspaceFile(context.Background(), "ws", bad); err == nil {
			t.Fatalf("expected error for unsafe path %q", bad)
		}
	}

	// GitRoot takes precedence over Directory when set.
	gitAdapter := newPgOntologyEdgeEvidenceAdapter(nil, stubWSRootReader{dir: outside, gitRoot: root})
	gotGitHash, gitExists, gitErr := gitAdapter.HashWorkspaceFile(context.Background(), "ws", "spec/a.spock")
	if gitErr != nil || !gitExists || gotGitHash != wantHash {
		t.Fatalf("gitRoot precedence: hash=%q exists=%v err=%v", gotGitHash, gitExists, gitErr)
	}
}
