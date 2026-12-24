package toolerror

import (
	"context"
	"testing"
	"time"
)

type trFakeLister struct{ errors []ToolError }

func (l *trFakeLister) ListErrors(_ context.Context) ([]ToolError, error) {
	return l.errors, nil
}

func TestReportService_Report_AggregatesByToolAndStatus(t *testing.T) {
	now := time.Now()
	lister := &trFakeLister{errors: []ToolError{
		{ToolName: "kanban.epic-complete", StatusCode: 422, OccurredAt: now},
		{ToolName: "kanban.epic-complete", StatusCode: 422, OccurredAt: now},
		{ToolName: "kanban.epic-complete", StatusCode: 403, OccurredAt: now},
		{ToolName: "oracle.stale-report", StatusCode: 405, OccurredAt: now},
	}}
	svc := NewReportService(lister)

	report, err := svc.Report(context.Background())
	if err != nil {
		t.Fatalf("Report: %v", err)
	}
	if report.TotalErrors != 4 {
		t.Fatalf("TotalErrors = %d, want 4", report.TotalErrors)
	}
	if len(report.Groups) != 3 {
		t.Fatalf("Groups = %+v, want 3 buckets", report.Groups)
	}
	// Most frequent first.
	top := report.Groups[0]
	if top.ToolName != "kanban.epic-complete" || top.StatusCode != 422 || top.Count != 2 {
		t.Fatalf("top group = %+v, want kanban.epic-complete/422 count=2", top)
	}
}

func TestReportService_Report_EmptyWorkspace(t *testing.T) {
	svc := NewReportService(&trFakeLister{})

	report, err := svc.Report(context.Background())
	if err != nil {
		t.Fatalf("Report: %v", err)
	}
	if report.TotalErrors != 0 || len(report.Groups) != 0 {
		t.Fatalf("report = %+v, want empty", report)
	}
}
