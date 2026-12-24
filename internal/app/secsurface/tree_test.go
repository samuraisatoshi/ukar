package secsurfaceapp

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/secsurface"
)

func defaultTrees(t *testing.T) (secsurface.RuleSet, []secsurface.Tree) {
	t.Helper()
	rs, err := loadWithPacks(t, defaultTBox(t), DefaultSources())
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	trees, err := rs.CompileTrees()
	if err != nil {
		t.Fatalf("trees: %v", err)
	}
	return rs, trees
}

func leaves(n *secsurface.Node, out *[]secsurface.Leaf) {
	if n.Leaf != nil {
		*out = append(*out, *n.Leaf)
		return
	}
	for _, b := range n.Branches {
		leaves(b.Node, out)
	}
}

// TestDatastoreCheckReachesEachDatastoreLeaf: a check written for the class datastore is in each leaf of its subclasses.
func TestDatastoreCheckReachesEachDatastoreLeaf(t *testing.T) {
	_, trees := defaultTrees(t)
	for _, typeID := range []string{"firestore_database", "firebase_rtdb"} {
		res := secsurface.TreeFor(trees, "gcp", typeID)
		if res.Status != secsurface.StatusTree {
			t.Fatalf("%s: status %s", typeID, res.Status)
		}
		var ls []secsurface.Leaf
		leaves(res.Tree.Root, &ls)
		for _, l := range ls {
			if !contains(l.Checks, "datastore-access-control") {
				t.Errorf("%s: leaf %+v lacks the inherited check datastore-access-control", typeID, l)
			}
		}
	}
}

// questionsOf gives the questions that a tree asks, with the values of their branches.
func questionsOf(n *secsurface.Node, out map[string][]string) {
	if n.Leaf != nil {
		return
	}
	var vals []string
	for _, b := range n.Branches {
		vals = append(vals, b.Value)
		questionsOf(b.Node, out)
	}
	out[n.Question] = vals
}

// answerSets gives every answer set over the questions: each known value, unknown, and no answer.
func answerSets(qs map[string][]string) []secsurface.Answers {
	sets := []secsurface.Answers{{}}
	for _, k := range sortedKeys(qs) {
		var next []secsurface.Answers
		for _, a := range sets {
			next = append(next, a)
			for _, v := range qs[k] {
				b := secsurface.Answers{k: v}
				for kk, vv := range a {
					b[kk] = vv
				}
				next = append(next, b)
			}
		}
		sets = next
	}
	return sets
}

// completions gives the complete answer sets that agree with a on each known answer.
func completions(qs map[string][]string, a secsurface.Answers) []secsurface.Answers {
	out := []secsurface.Answers{{}}
	for _, k := range sortedKeys(qs) {
		var next []secsurface.Answers
		for _, c := range out {
			for _, v := range qs[k] {
				if v == secsurface.Unknown || (a[k] != "" && a[k] != secsurface.Unknown && a[k] != v) {
					continue
				}
				d := secsurface.Answers{k: v}
				for kk, vv := range c {
					d[kk] = vv
				}
				next = append(next, d)
			}
		}
		out = next
	}
	return out
}

// TestTreeInvariants checks totality, no silent pass and monotonic gate on each tree, for each answer set.
func TestTreeInvariants(t *testing.T) {
	rs, trees := defaultTrees(t)
	for _, tr := range trees {
		qs := map[string][]string{}
		questionsOf(tr.Root, qs)
		for _, a := range answerSets(qs) {
			leaf, err := tr.Evaluate(a) // totality: each answer set reaches a leaf
			if err != nil {
				t.Fatalf("%s: totality: %v", tr.Type, err)
			}
			want := map[string]bool{} // no silent pass: the leaf is the union over each completion
			for _, c := range completions(qs, a) {
				for _, ch := range rs.RequiredChecks(tr.Type, c) {
					want[ch] = true
				}
			}
			if !reflect.DeepEqual(setOf(leaf.Checks), want) {
				t.Fatalf("%s %v: no silent pass: leaf %v, completions need %v", tr.Type, a, leaf.Checks, want)
			}
			for k, v := range a { // monotonic gate: unknown never removes a check
				if v == secsurface.Unknown {
					continue
				}
				b := secsurface.Answers{}
				for kk, vv := range a {
					b[kk] = vv
				}
				b[k] = secsurface.Unknown
				weaker, _ := tr.Evaluate(b)
				for _, ch := range leaf.Checks {
					if !contains(weaker.Checks, ch) {
						t.Fatalf("%s %v: monotonic gate: %s unknown drops %s", tr.Type, a, k, ch)
					}
				}
			}
		}
	}
}

func TestExportIsByteEqualAndGolden(t *testing.T) {
	rs1, trees1 := defaultTrees(t)
	rs2, trees2 := defaultTrees(t)
	b1, err1 := rs1.ExportJSON(trees1)
	b2, err2 := rs2.ExportJSON(trees2)
	if err1 != nil || err2 != nil || !bytes.Equal(b1, b2) {
		t.Fatalf("two loads must give byte-equal exports: %v %v", err1, err2)
	}
	svc := secsurface.TreeFor(trees1, "gcp", "service")
	if svc.Status != secsurface.StatusTree {
		t.Fatalf("gcp/service: %s", svc.Status)
	}
	mmd := svc.Tree.Mermaid()
	for _, tr := range trees1 { // each tree exports, with one Mermaid node for each tree node
		m := tr.Mermaid()
		var ls []secsurface.Leaf
		leaves(tr.Root, &ls)
		qs := map[string][]string{}
		questionsOf(tr.Root, qs)
		nodes := strings.Count(m, "[\"") + strings.Count(m, "{\"")
		if !strings.HasPrefix(m, "flowchart TD\n") || nodes < len(ls)+len(qs) || nodes != countNodes(tr.Root) {
			t.Errorf("%s/%s: mermaid has %d nodes, the tree has %d", tr.Platform, tr.Type, nodes, countNodes(tr.Root))
		}
	}
	sum := sha256.Sum256(b1) // the full export is large: pin its hash; the Mermaid golden stays readable
	golden(t, "trees.golden.sha256", []byte(hex.EncodeToString(sum[:])+"\n"))
	golden(t, "service.golden.mmd", []byte(mmd))
}

func TestNoTreeAndReportKey(t *testing.T) {
	rs, trees := defaultTrees(t)
	if res := secsurface.TreeFor(trees, "aws", "aws_lambda"); res.Status != secsurface.StatusNoTree || res.Tree != nil {
		t.Errorf("a pair with no tree must be no_tree: %+v", res)
	}
	k, err := rs.ReportKeyFor("WS", "0123abc")
	if err != nil || k.PackHash != rs.Hash() || k.TBoxHash != rs.TBoxHash() {
		t.Errorf("report key: %+v %v", k, err)
	}
	if _, err := rs.ReportKeyFor("WS", ""); err == nil {
		t.Errorf("a report key without a sha must be refused")
	}
}

// golden compares with testdata/<name>. UKAR_UPDATE_GOLDEN=1 writes the file.
func golden(t *testing.T, name string, got []byte) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if os.Getenv("UKAR_UPDATE_GOLDEN") == "1" {
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatalf("write golden: %v", err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read golden: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("%s differs from the golden file; run with UKAR_UPDATE_GOLDEN=1 after a reviewed change", name)
	}
}

func contains(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

func setOf(xs []string) map[string]bool {
	m := map[string]bool{}
	for _, x := range xs {
		m[x] = true
	}
	return m
}

func sortedKeys(m map[string][]string) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j] < out[j-1]; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

// TestCheckOnRootClassReachesEveryLeaf: a rule on the root class applies to each type through the whole is_a chain.
func TestCheckOnRootClassReachesEveryLeaf(t *testing.T) {
	rs, err := loadWithPacks(t, defaultTBox(t), withRules("  - {id: root-rule, head: {pred: check, name: client-app-auth}, body: [{pred: class, name: resource}]}\n"))
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	trees, err := rs.CompileTrees()
	if err != nil {
		t.Fatalf("trees: %v", err)
	}
	for _, tr := range trees {
		var ls []secsurface.Leaf
		leaves(tr.Root, &ls)
		for _, l := range ls {
			if !contains(l.Checks, "client-app-auth") {
				t.Fatalf("%s/%s: leaf %+v lacks the check on the root class", tr.Platform, tr.Type, l)
			}
		}
	}
}

func countNodes(n *secsurface.Node) int {
	c := 1
	for _, b := range n.Branches {
		c += countNodes(b.Node)
	}
	return c
}

// TestGenomeChecksAttachToContainers: a pack check with no rule gets the implicit class rule. The genome is on the
// class container, so it is in each leaf of a project tree and in no leaf of a workload tree.
func TestGenomeChecksAttachToContainers(t *testing.T) {
	_, trees := defaultTrees(t)
	for typeID, want := range map[string]bool{"project": true, "service": false} {
		res := secsurface.TreeFor(trees, "gcp", typeID)
		if res.Status != secsurface.StatusTree {
			t.Fatalf("gcp/%s: %s", typeID, res.Status)
		}
		var ls []secsurface.Leaf
		leaves(res.Tree.Root, &ls)
		for _, l := range ls {
			if contains(l.Checks, "genome-fail-closed") != want {
				t.Errorf("gcp/%s: leaf %v: genome present must be %v", typeID, l.Checks, want)
			}
		}
	}
}
