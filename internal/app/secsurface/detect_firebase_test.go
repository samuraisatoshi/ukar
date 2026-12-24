package secsurfaceapp

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/secsurface"
)

// firebaseFixture reads one folder of testdata/firebase as a commit tree.
func firebaseFixture(t *testing.T, name string) memTree {
	t.Helper()
	root := filepath.Join("testdata", "firebase", name)
	tree := memTree{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, p)
		// A fixture firebase.json is stored as firebase.json.in, so the check of this repository does not read it.
		tree[strings.TrimSuffix(filepath.ToSlash(rel), ".in")] = string(b)
		return err
	})
	if err != nil {
		t.Fatalf("fixture %s: %v", name, err)
	}
	return tree
}

// firebaseChecks gives the firebase_rules checks of the real packs, sorted by id.
func firebaseChecks(t *testing.T) []secsurface.Check {
	t.Helper()
	var out []secsurface.Check
	for _, p := range defaultPacks(t).Packs {
		for id, c := range p.Checks {
			if c.Detector.Kind == secsurface.DetectorFirebaseRules {
				c.ID = id
				out = append(out, c)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func runFirebase(t *testing.T, tree memTree, checks []secsurface.Check) string {
	t.Helper()
	d := NewDetectors(DetectorDeps{Tree: tree, Listing: secsurface.TreeListing{Files: tree.files()}})[secsurface.DetectorFirebaseRules]
	var b strings.Builder
	for _, c := range checks {
		r := d.Detect(context.Background(), tgt, c)
		if r.Err != nil {
			fmt.Fprintf(&b, "%s ERROR %v\n", c.ID, r.Err)
			continue
		}
		for _, o := range r.Outcomes {
			fmt.Fprintf(&b, "%s %s %s %s\n", c.ID, o.Verdict, o.Subject, strings.Join(o.Evidence, " | "))
		}
	}
	return b.String()
}

// TestFirebaseRulesGolden: one fixture for each bad rule, one safe set, and the bad shapes.
func TestFirebaseRulesGolden(t *testing.T) {
	checks := firebaseChecks(t)
	if len(checks) != 8 {
		t.Fatalf("want the 8 firebase_rules checks of the real packs, got %d", len(checks))
	}
	for _, c := range checks {
		if c.Severity != secsurface.SeverityCritical {
			t.Errorf("%s must be critical, got %s", c.ID, c.Severity)
		}
	}
	cases := []string{"safe", "rtdb-open", "missing-rules", "firestore-open", "storage-open", "bad-json", "outside"}
	var all strings.Builder
	for _, name := range cases {
		fmt.Fprintf(&all, "## %s\n%s", name, runFirebase(t, firebaseFixture(t, name), checks))
	}
	got := all.String()
	golden(t, "firebase.golden.txt", []byte(got))
	safe := runFirebase(t, firebaseFixture(t, "safe"), checks)
	if strings.Contains(safe, " fail ") || strings.Contains(safe, "ERROR") {
		t.Errorf("the safe set must pass every check:\n%s", safe)
	}
	for name, prefix := range map[string]string{"bad-json": "", "outside": "firestore-"} {
		for _, line := range strings.Split(strings.TrimSpace(runFirebase(t, firebaseFixture(t, name), checks)), "\n") {
			if strings.HasPrefix(line, prefix) && !strings.Contains(line, " ERROR ") {
				t.Errorf("%s: a bad shape must be an error, never a verdict: %s", name, line)
			}
		}
	}
}

// TestFirebaseCommentsDoNotFail: an open rule in a comment does not fail; the same rule as code does.
func TestFirebaseCommentsDoNotFail(t *testing.T) {
	code := "allow read, write: if true;"
	if len(ruleLineHits("f", []byte("// "+code+"\n/* "+code+" */\n"), allowIfTrue)) != 0 {
		t.Error("a commented rule must not fail")
	}
	if got := ruleLineHits("f", []byte("/* a\nb */\n"+code), allowIfTrue); len(got) != 1 || got[0] != "f:3" {
		t.Errorf("a rule after a block comment keeps its line number: %v", got)
	}
	if len(ruleLineHits("f", []byte(`allow read: if request.auth != null;`), allowIfTrue)) != 0 {
		t.Error("a rule with a real condition must not fail")
	}
}
