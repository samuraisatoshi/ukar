package dmapp

import (
	"context"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

type fakeBusinessImpactReader struct {
	impact *BusinessImpact
	brief  *OntologyBriefSummary
	docs   map[string][]string
}

func (f fakeBusinessImpactReader) ResolveBusinessImpact(_ context.Context, _ string, _ []string) (*BusinessImpact, error) {
	return f.impact, nil
}
func (f fakeBusinessImpactReader) WorkspaceOntologyBrief(_ context.Context, _ string, _ []domainmap.CodeEntity) (*OntologyBriefSummary, error) {
	return f.brief, nil
}
func (f fakeBusinessImpactReader) CardOntologySummary(_ context.Context, _ string, _ []domainmap.CodeEntity) (*BusinessImpact, error) {
	return f.impact, nil
}
func (f fakeBusinessImpactReader) LinkedDocIDsByPackage(_ context.Context, _ string) (map[string][]string, error) {
	return f.docs, nil
}

func TestBusinessImpactAndStructuredDocCorrelation(t *testing.T) {
	reader := fakeBusinessImpactReader{
		impact: &BusinessImpact{
			BusinessRules:       []OntologyRef{{ID: "BR-1", Kind: "business_rule", Title: "Check rule", Status: "verified"}},
			VerificationTargets: []string{"pkg.TestRule"},
		},
		brief: &OntologyBriefSummary{
			TotalNodes: 4, TotalEdges: 6, MappedCodeEntities: 2, UnmappedCriticalSymbols: 1,
		},
		docs: map[string][]string{
			"internal/app/foo": {"CD-STRUCT"},
		},
	}

	impactSvc := NewImpactService(nil).WithOntologyReader(reader)
	bi, err := impactSvc.BusinessImpact(context.Background(), "ws-1", "pkg.Foo", []string{"pkg.Bar"})
	if err != nil || bi == nil || len(bi.BusinessRules) != 1 || bi.BusinessRules[0].ID != "BR-1" {
		t.Fatalf("unexpected business impact: %+v err=%v", bi, err)
	}

	// Structured doc correlation prefers linkedByPkg over substring fallback.
	matched := resolveStructuredCorrelatables([]string{"CD-STRUCT"}, map[string]correlatable{
		"CD-STRUCT": {id: "CD-STRUCT", docType: "card", title: "Structured"},
	})
	if len(matched) != 1 || matched[0].id != "CD-STRUCT" {
		t.Fatalf("expected structured match CD-STRUCT, got %+v", matched)
	}
}
