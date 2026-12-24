// Package oraclestale — ports.go
// StatusTracker (CD-ORACLE-STALENESS-WATCH-T01, EP-106 Wave 4) tracks which
// oracle guides may be stale after a commit changes an MCP tool's handler.
// A separate, out-of-scope component (a commit hook) decides which tool
// names changed and calls MarkNeedsReview; this package only owns the
// needs_review/ok state machine. Ports are narrow and consumer-defined; the
// concrete Postgres adapter for GuideStatusStore lands in a later stage of
// this epic — tests here use an in-memory fake.
package oraclestale

import (
	"context"
	"time"

	"github.com/samuraisatoshi/ukar/internal/app/oracleaudit"
)

// ReviewStatus is the lifecycle state of a guide's staleness watch entry.
type ReviewStatus string

const (
	// StatusOK means the guide is believed current for this tool.
	StatusOK ReviewStatus = "ok"
	// StatusNeedsReview means a commit changed the tool's handler and no
	// human/pipeline has re-verified the guide since.
	StatusNeedsReview ReviewStatus = "needs_review"
)

// GuideStatus is the staleness watch state for one tool's documentation.
type GuideStatus struct {
	ToolName        string
	Status          ReviewStatus
	LastCommitSHA   string
	LastCommitFiles []string
	MarkedAt        time.Time
}

// GuideStatusStore persists GuideStatus rows keyed by tool_name. The
// concrete Postgres adapter is out of scope for this card; tests use an
// in-memory fake.
type GuideStatusStore interface {
	Upsert(ctx context.Context, s GuideStatus) error
	Get(ctx context.Context, toolName string) (GuideStatus, error)
	ListByStatus(ctx context.Context, status string) ([]GuideStatus, error)
}

// RelatedToolsSource is an alias for oracleaudit's existing port — the same
// guide -> related_tools map CoverageAudit already reads. Aliased (not
// redefined) so both packages stay backed by exactly one adapter.
type RelatedToolsSource = oracleaudit.GuideRelatedToolsSource
