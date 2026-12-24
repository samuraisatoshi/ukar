package skillforgeapp_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestPromotionGate_OnlyPromoteWritesLiveCommandPaths is the mandatory static
// audit from CD-SKILLFORGE-PROMOTION-MCP: no function in this package other
// than PromotionService.Promote may ever write a file while referencing a
// LIVE command path (.ukar/commands/global or .claude/commands) — the only way
// a candidate's BodyTemplate can reach a live, Claude/ukar-loaded command file
// is through Promote's explicit by_human-gated flow.
//
// Detection is deliberately literal-based, not purely "any os.WriteFile
// call": announceReady (candidate_detection_service.go) also calls
// writeFileEnsureDir, but only for the STAGING path
// (.ukar/commands/candidates/<slug>.md), which must remain unrestricted — the
// invariant this audit protects is specifically about the two LIVE
// directories, not about the shared low-level write helper.
func TestPromotionGate_OnlyPromoteWritesLiveCommandPaths(t *testing.T) {
	const liveGlobalMarker = "commands/global"  // from filepath.Join(root, ".ukar/commands/global", ...)
	const liveClaudeMarker = ".claude/commands" // from filepath.Join(root, ".claude/commands", ...)
	const writeMarkers = "os.WriteFile"         // present directly or via writeFileEnsureDir's own body

	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatalf("glob: %v", err)
	}
	if len(files) == 0 {
		t.Fatal("glob found no .go files — test is running from the wrong directory")
	}

	fset := token.NewFileSet()
	foundAnyLiveTouch := false

	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		f, err := parser.ParseFile(fset, path, src, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", path, err)
		}

		ast.Inspect(f, func(n ast.Node) bool {
			fn, ok := n.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				return true
			}
			start := fset.Position(fn.Body.Pos()).Offset
			end := fset.Position(fn.Body.End()).Offset
			body := string(src[start:end])

			touchesLive := strings.Contains(body, liveGlobalMarker) || strings.Contains(body, liveClaudeMarker)
			writesSomething := strings.Contains(body, writeMarkers) || strings.Contains(body, "writeFileEnsureDir")
			if !touchesLive || !writesSomething {
				return true
			}

			foundAnyLiveTouch = true
			qualifiedName := fn.Name.Name
			if fn.Recv != nil && len(fn.Recv.List) > 0 {
				switch recvType := fn.Recv.List[0].Type.(type) {
				case *ast.StarExpr:
					if ident, ok := recvType.X.(*ast.Ident); ok {
						qualifiedName = ident.Name + "." + qualifiedName
					}
				case *ast.Ident:
					qualifiedName = recvType.Name + "." + qualifiedName
				}
			}
			if qualifiedName != "PromotionService.Promote" {
				t.Errorf("function %s (in %s) references a live command path AND writes a file — only PromotionService.Promote may do this", qualifiedName, path)
			}
			return true
		})
	}

	if !foundAnyLiveTouch {
		t.Fatal("audit found NO function touching a live command path at all — Promote's live-path write may have been refactored away (e.g. path literals changed) without this test's detection heuristic being updated; investigate before trusting a green run")
	}
}
