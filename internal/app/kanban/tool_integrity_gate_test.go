package kbapp

import (
	"context"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// stubRAG is a configurable ToolIntegrityPort for unit tests.
type stubRAG struct {
	results []domainmap.DomainMapSearchResult
	err     error
}

func (s *stubRAG) QueryByWorkspace(_ context.Context, _, _ string, _ int) ([]domainmap.DomainMapSearchResult, error) {
	return s.results, s.err
}

func kbCard(title, desc string) kanban.Card {
	return kanban.Card{Title: title, Description: desc, Status: kanban.StatusBacklog}
}

func hit(entity string, score float32) domainmap.DomainMapSearchResult {
	return domainmap.DomainMapSearchResult{EntityID: entity, Score: score}
}

// ---------------------------------------------------------------------------
// isFeatToolCard
// ---------------------------------------------------------------------------

func TestIsFeatToolCard_Mcp(t *testing.T) {
	if !isFeatToolCard("feat(mcp): kanban.card-patch — unified card mutations") {
		t.Fatal("expected true for feat(mcp)")
	}
}

func TestIsFeatToolCard_Tool(t *testing.T) {
	if !isFeatToolCard("feat(tool): deploy.manifest-patch") {
		t.Fatal("expected true for feat(tool)")
	}
}

func TestIsFeatToolCard_NotTool(t *testing.T) {
	if isFeatToolCard("fix(httpapi): backward_compat.go wrappers") {
		t.Fatal("expected false for non-tool card")
	}
}

// ---------------------------------------------------------------------------
// extractToolName
// ---------------------------------------------------------------------------

func TestExtractToolName_Valid(t *testing.T) {
	cases := []struct{ in, want string }{
		{"deploy.manifest-patch — replace 5 shallow tools", "deploy.manifest-patch"},
		{"iac.config-manage", "iac.config-manage"},
		{"kanban.card-patch", "kanban.card-patch"},
	}
	for _, c := range cases {
		got := extractToolName(c.in)
		if got != c.want {
			t.Errorf("extractToolName(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestExtractToolName_NoToolName(t *testing.T) {
	if got := extractToolName("replace all shallow deploy tools"); got != "" {
		t.Errorf("expected empty, got %q", got)
	}
}

// ---------------------------------------------------------------------------
// toolIntegrityGate.check — name convention
// ---------------------------------------------------------------------------

func TestGate_ValidName_NoConventionAdvisory(t *testing.T) {
	g := &toolIntegrityGate{rag: &stubRAG{}, workspaceID: "ws"}
	r := g.check(context.Background(), kbCard("feat(mcp): deploy.manifest-patch — unified mutations", ""))
	for _, a := range r.advisories {
		if strings.Contains(a, "does not follow") {
			t.Errorf("unexpected advisory for valid name: %s", a)
		}
	}
}

func TestGate_InvalidName_Advisory(t *testing.T) {
	g := &toolIntegrityGate{rag: &stubRAG{}, workspaceID: "ws"}
	// deploy.manifest has no verb suffix — invalid convention (needs domain.verb-noun).
	r := g.check(context.Background(), kbCard("feat(mcp): deploy.manifest — missing verb suffix", ""))
	if !anyContains(r.advisories, "does not follow") {
		t.Error("expected name-convention advisory: deploy.manifest has no verb-noun suffix")
	}
}

// ---------------------------------------------------------------------------
// toolIntegrityGate.check — overlap detection
// ---------------------------------------------------------------------------

// 5 clean cases (no block)

func TestGate_OverlapBelow085_NoBlock(t *testing.T) {
	g := &toolIntegrityGate{rag: &stubRAG{results: []domainmap.DomainMapSearchResult{
		hit("deploy.manifest-add-env-var", 0.82),
		hit("deploy.manifest-save", 0.70),
	}}, workspaceID: "ws"}
	r := g.check(context.Background(), kbCard("feat(mcp): deploy.manifest-patch — new deep tool", "replaces add-env-var and friends"))
	if r.blockReason != "" {
		t.Errorf("should not block below threshold, got: %s", r.blockReason)
	}
}

func TestGate_NoRagResults_NoBlock(t *testing.T) {
	g := &toolIntegrityGate{rag: &stubRAG{results: nil}, workspaceID: "ws"}
	r := g.check(context.Background(), kbCard("feat(mcp): obs.trace-query — query distributed traces", ""))
	if r.blockReason != "" {
		t.Errorf("no results → no block, got: %s", r.blockReason)
	}
}

func TestGate_NilRag_NeverBlocks(t *testing.T) {
	g := &toolIntegrityGate{rag: nil, workspaceID: "ws"}
	r := g.check(context.Background(), kbCard("feat(mcp): obs.trace-query", ""))
	if r.blockReason != "" {
		t.Error("nil RAG should never block")
	}
}

func TestGate_Score084_NoBlock(t *testing.T) {
	g := &toolIntegrityGate{rag: &stubRAG{results: []domainmap.DomainMapSearchResult{
		hit("kanban.card-move", 0.84),
	}}, workspaceID: "ws"}
	r := g.check(context.Background(), kbCard("feat(mcp): kanban.card-transition", ""))
	if r.blockReason != "" {
		t.Error("0.84 < 0.85 should not block")
	}
}

func TestGate_NonFeatCard_NoCheck(t *testing.T) {
	g := &toolIntegrityGate{rag: &stubRAG{results: []domainmap.DomainMapSearchResult{
		hit("kanban.card-move", 0.99),
	}}, workspaceID: "ws"}
	r := g.check(context.Background(), kbCard("refactor(httpapi): extract sub-packages", ""))
	if r.blockReason != "" || len(r.advisories) != 0 {
		t.Error("non-feat card should return zero result")
	}
}

// 5 overlap cases (should block)

func TestGate_OverlapExact085_Blocks(t *testing.T) {
	g := &toolIntegrityGate{rag: &stubRAG{results: []domainmap.DomainMapSearchResult{
		hit("deploy.manifest-add-env-var", 0.85),
	}}, workspaceID: "ws"}
	r := g.check(context.Background(), kbCard("feat(mcp): deploy.env-var-manager", "manages env vars on manifests"))
	if r.blockReason == "" {
		t.Error("should block at exact threshold 0.85")
	}
}

func TestGate_OverlapAbove085_Blocks(t *testing.T) {
	g := &toolIntegrityGate{rag: &stubRAG{results: []domainmap.DomainMapSearchResult{
		hit("kanban.card-move", 0.91),
	}}, workspaceID: "ws"}
	r := g.check(context.Background(), kbCard("feat(tool): kanban.card-transition — move card through FSM", ""))
	if r.blockReason == "" {
		t.Error("should block above threshold 0.85")
	}
	if r.overlapTool != "kanban.card-move" {
		t.Errorf("overlapTool = %q, want kanban.card-move", r.overlapTool)
	}
}

func TestGate_MultipleHits_BlocksOnFirst(t *testing.T) {
	g := &toolIntegrityGate{rag: &stubRAG{results: []domainmap.DomainMapSearchResult{
		hit("iac.config-upsert", 0.88),
		hit("iac.config-promote", 0.91),
	}}, workspaceID: "ws"}
	r := g.check(context.Background(), kbCard("feat(tool): iac.config-upsert-v2 — enhanced upsert", ""))
	if r.overlapTool != "iac.config-upsert" {
		t.Errorf("should block on first hit, got: %s", r.overlapTool)
	}
}

func TestGate_OverlapWithBadName_BlockAndAdvisory(t *testing.T) {
	g := &toolIntegrityGate{rag: &stubRAG{results: []domainmap.DomainMapSearchResult{
		hit("vault.file-read", 0.90),
	}}, workspaceID: "ws"}
	// vault.fileRead has a dot but uses camelCase verb — invalid convention
	r := g.check(context.Background(), kbCard("feat(mcp): vault.fileRead — bad casing and overlap", ""))
	if r.blockReason == "" {
		t.Error("should block on overlap")
	}
	if !anyContains(r.advisories, "does not follow") {
		t.Error("should also advisory on bad name")
	}
}

func TestGate_HighScore_BlockReasonContainsEntityID(t *testing.T) {
	g := &toolIntegrityGate{rag: &stubRAG{results: []domainmap.DomainMapSearchResult{
		hit("deploy.manifest-save", 0.95),
	}}, workspaceID: "ws"}
	r := g.check(context.Background(), kbCard("feat(mcp): deploy.manifest-persist", ""))
	if !strings.Contains(r.blockReason, "deploy.manifest-save") {
		t.Errorf("block reason should include entity ID, got: %s", r.blockReason)
	}
}

// ---------------------------------------------------------------------------
// helpers
// ---------------------------------------------------------------------------

func anyContains(ss []string, sub string) bool {
	for _, s := range ss {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}
