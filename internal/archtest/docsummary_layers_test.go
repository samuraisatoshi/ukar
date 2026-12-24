package archtest

import (
	"os"
	"path/filepath"
	"testing"
)

// repoRoot walks up from the test folder to the folder with go.mod.
func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.mod not found above the test folder")
		}
		dir = parent
	}
}

// The docsummary context follows its layer rules on the real tree (CD-DOC-SUMMARIZE-TOOL-D1).
func TestDocSummaryLayers_RealTree(t *testing.T) {
	root := repoRoot(t)
	mod, err := ModulePath(root)
	if err != nil {
		t.Fatal(err)
	}
	got, err := CheckLayers(root, DocSummaryRules(mod))
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range got {
		t.Error(v.String())
	}
}
