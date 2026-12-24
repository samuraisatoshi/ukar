package ref

// secsurf_resolver.go — ref:secsurf-report:<key> serves a stored security surface report (CD-SECSURF-EVALUATOR).
// The key starts with "<workspace>@"; a caller of another workspace cannot read it.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// SecSurfReportGetter reads the report bytes by key.
type SecSurfReportGetter interface {
	Get(ctx context.Context, key string) ([]byte, bool, error)
}

// SecSurfReportResolver serves the reports.
type SecSurfReportResolver struct{ reports SecSurfReportGetter }

// NewSecSurfReportResolver builds the resolver.
func NewSecSurfReportResolver(reports SecSurfReportGetter) *SecSurfReportResolver {
	return &SecSurfReportResolver{reports: reports}
}

// Kind is secsurf-report.
func (r *SecSurfReportResolver) Kind() string { return "secsurf-report" }

// Read gives one page of the indented report.
func (r *SecSurfReportResolver) Read(ctx context.Context, scope Scope, id string, offset, limit int) (Chunk, error) {
	ws, _, ok := strings.Cut(id, "@")
	if !ok || ws == "" {
		return Chunk{}, fmt.Errorf("%w: secsurf-report id %q has no workspace", ErrBadRef, id)
	}
	if ws != scope.WorkspaceID {
		return Chunk{}, fmt.Errorf("%w: secsurf-report %s is not in workspace %s", ErrUnknownRef, id, scope.WorkspaceID)
	}
	raw, found, err := r.reports.Get(ctx, id)
	if err != nil {
		return Chunk{}, fmt.Errorf("ref: read secsurf-report %s: %w", id, err)
	}
	if !found {
		return Chunk{}, fmt.Errorf("%w: secsurf-report %s", ErrUnknownRef, id)
	}
	var out bytes.Buffer
	if err := json.Indent(&out, raw, "", "  "); err != nil {
		return Chunk{}, fmt.Errorf("ref: secsurf-report %s is not valid JSON: %w", id, err)
	}
	return PageLines(out.String(), offset, limit)
}
