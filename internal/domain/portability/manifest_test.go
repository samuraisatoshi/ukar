package portability_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/portability"
)

func validSHA() string { return strings.Repeat("a", 64) }

func TestParseCompressionProfile(t *testing.T) {
	if p, err := portability.ParseCompressionProfile(""); err != nil || p != portability.ProfileBalanced {
		t.Fatalf("empty profile: got %q, err=%v", p, err)
	}
	for _, raw := range []string{"fast", "balanced", "max-stream", "archival", "ARCHIVAL"} {
		if _, err := portability.ParseCompressionProfile(raw); err != nil {
			t.Errorf("valid profile %q failed: %v", raw, err)
		}
	}
	if _, err := portability.ParseCompressionProfile("bogus"); !errors.Is(err, portability.ErrInvalidProfile) {
		t.Fatalf("expected ErrInvalidProfile, got %v", err)
	}
}

func TestParseConflictPolicy(t *testing.T) {
	if p, err := portability.ParseConflictPolicy(""); err != nil || p != portability.ConflictFail {
		t.Fatalf("empty policy: got %q, err=%v", p, err)
	}
	if p, err := portability.ParseConflictPolicy("rename"); err != nil || p != portability.ConflictRename {
		t.Fatalf("rename policy: got %q, err=%v", p, err)
	}
	if _, err := portability.ParseConflictPolicy("overwrite"); !errors.Is(err, portability.ErrInvalidBundle) {
		t.Fatalf("expected ErrInvalidBundle, got %v", err)
	}
}

func TestValidateRelativePathAndConfineJoin(t *testing.T) {
	root := t.TempDir()
	bad := []string{
		"",
		"/etc/passwd",
		"../secret.md",
		"a/../../secret.md",
		"a\\b.md",
		"a\x00b.md",
		".",
		"..",
		"C:/Windows/win.ini",
	}
	for _, p := range bad {
		if err := portability.ValidateRelativePath(p); !errors.Is(err, portability.ErrPathTraversal) {
			t.Errorf("ValidateRelativePath(%q): expected ErrPathTraversal, got %v", p, err)
		}
		if _, err := portability.ConfineJoin(root, p); !errors.Is(err, portability.ErrPathTraversal) {
			t.Errorf("ConfineJoin(%q): expected ErrPathTraversal, got %v", p, err)
		}
	}
	got, err := portability.ConfineJoin(root, "notes/sub/doc.md")
	if err != nil {
		t.Fatalf("ConfineJoin valid path: %v", err)
	}
	if !strings.HasSuffix(got, "notes/sub/doc.md") {
		t.Fatalf("unexpected target path: %q", got)
	}
}

func TestBundleManifestValidate(t *testing.T) {
	m := portability.BundleManifest{
		Magic:             portability.BundleMagic,
		BundleVersion:     portability.BundleVersion,
		SchemaVersion:     170,
		ExportedAt:        time.Now().UTC(),
		SourceWorkspaceID: "ws-src_1",
		SourceVaultRel:    ".ukar/vault",
		Tables: []portability.TableEntry{
			{Name: "workspaces", RelPath: "tables/workspaces.ndjson", RowCount: 1, Bytes: 100, SHA256: validSHA()},
		},
		VaultFiles: []portability.VaultFileEntry{
			{RelPath: "vault/notes/a.md", Bytes: 10, SHA256: validSHA(), Mode: 0o644},
		},
	}
	if err := m.Validate(); err != nil {
		t.Fatalf("valid manifest failed: %v", err)
	}

	badMagic := m
	badMagic.Magic = "other.v1"
	if err := badMagic.Validate(); !errors.Is(err, portability.ErrInvalidBundle) {
		t.Errorf("bad magic: want ErrInvalidBundle, got %v", err)
	}

	badPath := m
	badPath.VaultFiles = []portability.VaultFileEntry{{RelPath: "../evil.md", SHA256: validSHA()}}
	if err := badPath.Validate(); !errors.Is(err, portability.ErrPathTraversal) {
		t.Errorf("traversal vault path: want ErrPathTraversal, got %v", err)
	}

	badHash := m
	badHash.Tables = []portability.TableEntry{{Name: "workspaces", RelPath: "tables/workspaces.ndjson", SHA256: "short"}}
	if err := badHash.Validate(); !errors.Is(err, portability.ErrInvalidBundle) {
		t.Errorf("short hash: want ErrInvalidBundle, got %v", err)
	}
}

