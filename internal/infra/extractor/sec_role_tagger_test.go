package extractor

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	dmapp "github.com/samuraisatoshi/ukar/internal/app/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

func TestSecRoleTaggerCountsFilesItDoesNotScan(t *testing.T) {
	rules, err := dmapp.DefaultSecRoleRules()
	if err != nil {
		t.Fatalf("rules: %v", err)
	}
	tagger := NewFileSecRoleTagger(rules)
	root := t.TempDir()
	big := bytes.Repeat([]byte("a"), maxSecRoleFileBytes+1)
	if err := os.WriteFile(filepath.Join(root, "bundle.js"), big, 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	res, err := tagger.TagScope(context.Background(), root, []domainmap.CodeEntity{{FQN: "b", File: "bundle.js", Line: 1, EndLine: 1}})
	if err != nil || res.LargeFiles != 1 || res.RulesHash == "" {
		t.Fatalf("a large file must be counted, not fail: res=%+v err=%v", res, err)
	}
	outside := filepath.Join(t.TempDir(), "x.go")
	if err := os.WriteFile(outside, []byte("package x\n"), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	for _, file := range []string{"../x.go", outside} {
		res, err := tagger.TagScope(context.Background(), root, []domainmap.CodeEntity{{FQN: "x", File: file, Line: 1, EndLine: 1}})
		if err != nil || res.OutsideRootFiles != 1 || len(res.Roles) != 0 {
			t.Errorf("a path that leaves the root must be counted and not read: %q res=%+v err=%v", file, res, err)
		}
	}
	res, err = tagger.TagScope(context.Background(), root, []domainmap.CodeEntity{{FQN: "g", File: "gone.go", Line: 1, EndLine: 1}})
	if err != nil || res.UnreadableFiles != 1 {
		t.Errorf("a missing file must be counted and must not fail the analyze: res=%+v err=%v", res, err)
	}
}
