//go:build cgo

package extractor_test

// conformance_contract_test.go — the cross-file call contract every extractor is held to
// (CD-DOMAINMAP-CROSS-FILE-CALL-CONFORMANCE, vault 12-Scope-Docs/CD-DOMAINMAP-CROSS-FILE-CALL-CONFORMANCE.md).

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

type ccCase string

const (
	ccReceiver   ccCase = "receiver"       // a call on a variable whose type is declared in another file
	ccFree       ccCase = "free-or-static" // a free function, or a static member reached by type name, of another file
	ccUnresolved ccCase = "unresolved"     // a call nobody declares: kept as written, never with a file path in front
)

var ccAllCases = []ccCase{ccReceiver, ccFree, ccUnresolved}

// ccFixture is one case in one language: the files, the calling entity and the expected callee.
type ccFixture struct {
	files      map[string]string // file name → source
	callerFile string
	caller     string // name of the calling entity
	calleeFile string // file that declares the callee; empty for ccUnresolved
	callee     string // name of the callee entity
	written    string // the call as written, expected as the target of ccUnresolved
}

type ccLanguage struct {
	name  string // matrix row: the language, with the mode when it matters
	newEx func() domainmap.Extractor
	mode  domainmap.ExtractMode // empty means the extractor's default
	cases map[ccCase]ccFixture  // a missing case does not apply to the language
}

// ccResult is the outcome of one case: whether the contract holds and why not.
type ccResult struct {
	language string
	kase     ccCase
	pass     bool
	why      string
}

func ccRun(t *testing.T, lang ccLanguage, kase ccCase, fx ccFixture) ccResult {
	t.Helper()
	root := t.TempDir()
	for name, src := range fx.files {
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	opts := domainmap.ExtractOptions{Root: root, WorkspaceID: "ws", Mode: lang.mode}
	res, err := lang.newEx().Extract(context.Background(), opts)
	if err != nil {
		t.Fatalf("%s %s: Extract: %v", lang.name, kase, err)
	}
	pass, why := ccJudgeCase(res, root, kase, fx)
	return ccResult{language: lang.name, kase: kase, pass: pass, why: why}
}

// ccJudgeCase applies the contract to an extraction result. It does not depend on how a
// language names entities: only on where a call ends and which entity it reaches. Files are
// compared by base name, which every fixture keeps unique, so symlinked temp dirs do not matter.
func ccJudgeCase(res domainmap.ExtractResult, root string, kase ccCase, fx ccFixture) (bool, string) {
	byFQN := map[string]domainmap.CodeEntity{}
	callers := map[string]bool{}
	for _, e := range res.Entities {
		byFQN[e.FQN] = e
		if e.Name == fx.caller && filepath.Base(e.File) == filepath.Base(fx.callerFile) {
			callers[e.FQN] = true
		}
	}
	var targets []string
	for _, r := range res.Relations {
		if r.Kind == domainmap.RelationKindCalls && callers[r.From] {
			targets = append(targets, r.To)
		}
	}
	sort.Strings(targets)
	if len(callers) == 0 {
		return false, "no entity named " + fx.caller + " in " + fx.callerFile
	}
	if kase == ccUnresolved {
		return ccJudgeUnresolved(targets, root, fx)
	}
	for _, to := range targets {
		if e, ok := byFQN[to]; ok && e.Name == fx.callee && filepath.Base(e.File) == filepath.Base(fx.calleeFile) {
			return true, ""
		}
	}
	return false, "calls from " + fx.caller + " end at " + strings.ReplaceAll(strings.Join(targets, ", "), filepath.ToSlash(root), "<root>")
}

func ccJudgeUnresolved(targets []string, root string, fx ccFixture) (bool, string) {
	prefix := filepath.ToSlash(root)
	kept := false
	for _, to := range targets {
		if strings.HasPrefix(filepath.ToSlash(to), prefix) {
			return false, "target " + strings.ReplaceAll(to, prefix, "<root>") + " carries the caller's file path"
		}
		if to == fx.written {
			kept = true
		}
	}
	if !kept {
		return false, "no call kept as written " + fx.written + "; targets: " + strings.Join(targets, ", ")
	}
	return true, ""
}

// ccJudgeBaseline compares the results with the known-gaps table: an unlisted failure and a
// listed gap that now passes are both violations, so the table is the pinned baseline.
func ccJudgeBaseline(results []ccResult, gaps map[string]map[ccCase]string) []string {
	var out []string
	for _, r := range results {
		card, listed := gaps[r.language][r.kase]
		switch {
		case !r.pass && !listed:
			out = append(out, r.language+"/"+string(r.kase)+" fails and is not in the known gaps: "+r.why)
		case r.pass && listed:
			out = append(out, r.language+"/"+string(r.kase)+" passes now: remove it from the known gaps ("+card+")")
		}
	}
	return out
}
