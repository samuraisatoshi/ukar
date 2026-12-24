package toolerror

import (
	"context"
	"fmt"
	"sort"
)

// Group is one (tool_name, status_code) bucket in the report.
type Group struct {
	ToolName   string `json:"tool_name"`
	StatusCode int    `json:"status_code"`
	Count      int    `json:"count"`
}

// Report is oracle.tool-error-report's response — the same
// "prioritized-by-frequency" shape as oracle.gaps-report, but grouped by
// (tool_name, status_code) rather than clustered by query similarity: a
// tool-execution error has an exact identity, no free-text query to embed.
type Report struct {
	TotalErrors int     `json:"total_errors"`
	Groups      []Group `json:"groups"`
}

// ReportService aggregates recorded tool-execution errors.
type ReportService struct {
	errors Lister
}

// NewReportService wires a ReportService.
func NewReportService(errors Lister) *ReportService {
	return &ReportService{errors: errors}
}

// Report groups every recorded error by (tool_name, status_code), sorted by
// frequency descending (ties broken by tool_name, then status_code, for a
// deterministic order).
func (s *ReportService) Report(ctx context.Context) (Report, error) {
	errs, err := s.errors.ListErrors(ctx)
	if err != nil {
		return Report{}, fmt.Errorf("toolerror: list errors: %w", err)
	}

	type key struct {
		tool string
		code int
	}
	counts := make(map[key]int, len(errs))
	for _, e := range errs {
		counts[key{e.ToolName, e.StatusCode}]++
	}

	groups := make([]Group, 0, len(counts))
	for k, c := range counts {
		groups = append(groups, Group{ToolName: k.tool, StatusCode: k.code, Count: c})
	}
	sort.Slice(groups, func(i, j int) bool {
		if groups[i].Count != groups[j].Count {
			return groups[i].Count > groups[j].Count
		}
		if groups[i].ToolName != groups[j].ToolName {
			return groups[i].ToolName < groups[j].ToolName
		}
		return groups[i].StatusCode < groups[j].StatusCode
	})

	return Report{TotalErrors: len(errs), Groups: groups}, nil
}
