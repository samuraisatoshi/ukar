package oracleaudit

import (
	"context"
	"errors"
	"reflect"
	"sort"
	"testing"
)

type fakeToolNames struct {
	names []string
	err   error
}

func (f fakeToolNames) ListToolNames(ctx context.Context) ([]string, error) { return f.names, f.err }

type fakeGuideRelated struct {
	related map[string][]string
	err     error
}

func (f fakeGuideRelated) ListGuideRelatedTools(ctx context.Context) (map[string][]string, error) {
	return f.related, f.err
}

type fakeViolations struct {
	files []string
	err   error
}

func (f fakeViolations) ListViolatingGuides(ctx context.Context) ([]string, error) {
	return f.files, f.err
}

type fakeGuidePrimary struct {
	primary map[string][]string
	err     error
}

func (f fakeGuidePrimary) ListGuidePrimaryTools(ctx context.Context) (map[string][]string, error) {
	return f.primary, f.err
}

func TestCoverageAudit_FullSetDiff(t *testing.T) {
	tools := fakeToolNames{names: []string{
		"rag.vault-search", "oracle.reindex", "vault.read-section", "kanban.card-get",
	}}
	guides := fakeGuideRelated{related: map[string][]string{
		"vault-search-guide": {"rag_vault-search", "rag.vault-index-stale"}, // alias hit + one dead name
		"oracle-guide":       {"oracle.reindex"},
		// kanban.card-get and vault.read-section are referenced by no guide.
	}}
	violations := fakeViolations{files: []string{"broken-guide"}}

	audit := NewCoverageAudit(tools, guides, violations, nil)
	report, err := audit.Audit(context.Background())
	if err != nil {
		t.Fatalf("Audit() error = %v", err)
	}

	if report.ToolsTotal != 4 {
		t.Errorf("ToolsTotal = %d, want 4", report.ToolsTotal)
	}
	if report.ToolsDocumentadas != 2 {
		t.Errorf("ToolsDocumentadas = %d, want 2", report.ToolsDocumentadas)
	}
	if report.CoberturaPct != 50 {
		t.Errorf("CoberturaPct = %v, want 50", report.CoberturaPct)
	}

	wantSemGuide := []string{"kanban.card-get", "vault.read-section"}
	sort.Strings(report.ToolsSemGuide)
	if !reflect.DeepEqual(report.ToolsSemGuide, wantSemGuide) {
		t.Errorf("ToolsSemGuide = %v, want %v", report.ToolsSemGuide, wantSemGuide)
	}

	wantDead := map[string][]string{"vault-search-guide": {"rag.vault-index-stale"}}
	if !reflect.DeepEqual(report.RelatedToolsMortos, wantDead) {
		t.Errorf("RelatedToolsMortos = %v, want %v", report.RelatedToolsMortos, wantDead)
	}

	wantForaDoRAG := []string{"broken-guide"}
	if !reflect.DeepEqual(report.GuidesForaDoRAG, wantForaDoRAG) {
		t.Errorf("GuidesForaDoRAG = %v, want %v", report.GuidesForaDoRAG, wantForaDoRAG)
	}
}

func TestCoverageAudit_NilViolationsSourceYieldsEmptySlice(t *testing.T) {
	tools := fakeToolNames{names: []string{"a.b"}}
	guides := fakeGuideRelated{related: map[string][]string{}}

	audit := NewCoverageAudit(tools, guides, nil, nil)
	report, err := audit.Audit(context.Background())
	if err != nil {
		t.Fatalf("Audit() error = %v", err)
	}
	if report.GuidesForaDoRAG == nil || len(report.GuidesForaDoRAG) != 0 {
		t.Errorf("GuidesForaDoRAG = %v, want empty non-nil slice", report.GuidesForaDoRAG)
	}
	if report.ToolsSemGuide == nil || len(report.ToolsSemGuide) != 1 {
		t.Errorf("ToolsSemGuide = %v, want [a.b]", report.ToolsSemGuide)
	}
}

func TestCoverageAudit_EmptyToolsZeroCoverage(t *testing.T) {
	tools := fakeToolNames{names: nil}
	guides := fakeGuideRelated{related: map[string][]string{}}

	audit := NewCoverageAudit(tools, guides, nil, nil)
	report, err := audit.Audit(context.Background())
	if err != nil {
		t.Fatalf("Audit() error = %v", err)
	}
	if report.ToolsTotal != 0 || report.CoberturaPct != 0 {
		t.Errorf("got total=%d pct=%v, want 0/0", report.ToolsTotal, report.CoberturaPct)
	}
}

func TestCoverageAudit_ErrorsPropagate(t *testing.T) {
	boom := errors.New("boom")

	t.Run("tool source error", func(t *testing.T) {
		audit := NewCoverageAudit(fakeToolNames{err: boom}, fakeGuideRelated{}, nil, nil)
		if _, err := audit.Audit(context.Background()); err == nil {
			t.Fatal("expected error, got nil")
		}
	})
	t.Run("guide source error", func(t *testing.T) {
		audit := NewCoverageAudit(fakeToolNames{}, fakeGuideRelated{err: boom}, nil, nil)
		if _, err := audit.Audit(context.Background()); err == nil {
			t.Fatal("expected error, got nil")
		}
	})
	t.Run("violations source error", func(t *testing.T) {
		audit := NewCoverageAudit(fakeToolNames{}, fakeGuideRelated{}, fakeViolations{err: boom}, nil)
		if _, err := audit.Audit(context.Background()); err == nil {
			t.Fatal("expected error, got nil")
		}
	})
	t.Run("primary tools source error", func(t *testing.T) {
		audit := NewCoverageAudit(fakeToolNames{}, fakeGuideRelated{}, nil, fakeGuidePrimary{err: boom})
		if _, err := audit.Audit(context.Background()); err == nil {
			t.Fatal("expected error, got nil")
		}
	})
}

func TestCoverageAudit_PrimaryToolsSelfDocumentation(t *testing.T) {
	tools := fakeToolNames{names: []string{
		"icg.viewer", "icg.derive-consumers", "kanban.workspace-reassign", "oracle.reindex",
	}}
	guides := fakeGuideRelated{related: map[string][]string{
		// oracle-guide declares related_tools explicitly; the other three
		// are orphan/umbrella guides with NO related_tools key at all —
		// exactly the false-negative gap this fix closes.
		"oracle-guide": {"oracle.reindex"},
	}}
	// Orphan single-tool guide: heading matches the tool name verbatim.
	// Orphan guide whose heading spells the domain/action separator as a
	// hyphen instead of a dot (fallback path). Umbrella guide with two
	// primary tool_name headings, neither declared via related_tools.
	primary := fakeGuidePrimary{primary: map[string][]string{
		"icg-viewer":                 {"icg.viewer"},
		"icg-derive-consumers-guide": {"icg-derive-consumers"},
		"umbrella-guide":             {"kanban.workspace-reassign", "kanban-workspace-reassign"},
	}}

	audit := NewCoverageAudit(tools, guides, nil, primary)
	report, err := audit.Audit(context.Background())
	if err != nil {
		t.Fatalf("Audit() error = %v", err)
	}

	if report.ToolsDocumentadas != 4 {
		t.Errorf("ToolsDocumentadas = %d, want 4 (all self-documented)", report.ToolsDocumentadas)
	}
	if len(report.ToolsSemGuide) != 0 {
		t.Errorf("ToolsSemGuide = %v, want empty", report.ToolsSemGuide)
	}
	if len(report.RelatedToolsMortos) != 0 {
		t.Errorf("RelatedToolsMortos = %v, want empty (self-names never counted as dead)", report.RelatedToolsMortos)
	}
}

func TestCoverageAudit_PrimaryToolsInvalidSelfNameSilentlyIgnored(t *testing.T) {
	tools := fakeToolNames{names: []string{"oracle.reindex"}}
	guides := fakeGuideRelated{related: map[string][]string{}}
	// "typo-d-heading" matches no real tool even after the hyphen->dot
	// fallback (only the first hyphen promotes: "typo.d-heading" isn't in
	// normTools either).
	primary := fakeGuidePrimary{primary: map[string][]string{
		"typo-guide": {"typo-d-heading"},
	}}

	audit := NewCoverageAudit(tools, guides, nil, primary)
	report, err := audit.Audit(context.Background())
	if err != nil {
		t.Fatalf("Audit() error = %v", err)
	}
	if report.ToolsDocumentadas != 0 {
		t.Errorf("ToolsDocumentadas = %d, want 0", report.ToolsDocumentadas)
	}
	if len(report.RelatedToolsMortos) != 0 {
		t.Errorf("RelatedToolsMortos = %v, want empty — invalid self-names are silently ignored, not reported as dead", report.RelatedToolsMortos)
	}
	if len(report.ToolsSemGuide) != 1 || report.ToolsSemGuide[0] != "oracle.reindex" {
		t.Errorf("ToolsSemGuide = %v, want [oracle.reindex]", report.ToolsSemGuide)
	}
}
