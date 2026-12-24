// Package oracleaudit — ports.go
// CoverageAudit (CD-ORACLE-COVERAGE-AUDIT / CT-ORAAUDIT-1) computes the real
// set-diff between MCP tools actually exposed and the tools documented in
// indexed oracle guides. Ports are narrow and consumer-defined; concrete
// adapters live in internal/infra/mcptools, internal/infra/postgres and
// internal/infra/httpapi/oracle.
package oracleaudit

import "context"

// ToolNameSource returns the distinct set of MCP tool names actually
// registered — the real "tools MCP expostas" surface, not a hand-maintained
// count. See ADR note in service.go for why this is sourced from the
// ukar-mcp TypeScript registerTool call sites rather than Go mux routes.
type ToolNameSource interface {
	ListToolNames(ctx context.Context) ([]string, error)
}

// GuideRelatedToolsSource returns, for every oracle guide indexed in the RAG
// namespace, the related_tools names declared in its frontmatter. Keyed by
// source_guide (filename without the .md extension).
type GuideRelatedToolsSource interface {
	ListGuideRelatedTools(ctx context.Context) (map[string][]string, error)
}

// GuidePrimaryToolsSource returns, for every oracle guide indexed in the RAG
// namespace, the primary tool_name values derived from its own H2 section
// headings (independent of any related_tools frontmatter declaration). This
// closes the false-negative gap for orphan single-tool guides and umbrella
// guides that never declare related_tools at all. Keyed by source_guide.
// Optional: a nil source disables self-documentation matching and preserves
// prior (related_tools-only) coverage semantics.
type GuidePrimaryToolsSource interface {
	ListGuidePrimaryTools(ctx context.Context) (map[string][]string, error)
}

// GuideViolationsSource lists oracle guides currently excluded from the RAG
// index by schema violations (oracle.reindex's readValidGuides skips any
// guide with a violation entirely — see internal/app/oracle/reindex_service.go).
// Optional: a nil source yields an empty guides_fora_do_rag[] in the report.
type GuideViolationsSource interface {
	ListViolatingGuides(ctx context.Context) ([]string, error)
}
