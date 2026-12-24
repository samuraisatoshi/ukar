// Package oracleaudit — service.go
// CoverageAudit computes the set-diff between MCP tools actually exposed and
// the tools documented in indexed oracle guides (related_tools frontmatter).
//
// Source-of-truth decision (CT-ORAAUDIT-1): tool names come from the ukar-mcp
// TypeScript registerTool call sites (internal/infra/mcptools.TSToolLister),
// not from introspecting the Go core's http.ServeMux. Rationale:
//   - "tools MCP realmente expostas" is, by definition, whatever an MCP
//     client's tools/list returns — that list is built exclusively from
//     server.registerTool(...) calls in ukar-mcp/src/tools/*.ts. A Go route
//     with no matching TS registration is not reachable by any MCP client
//     and isn't part of that surface; the TS call sites are the primary
//     source, the Go mux is an internal implementation detail behind it.
//   - Go's net/http.ServeMux (stdlib, 1.22+) exposes no route-enumeration
//     API. Making the mux introspectable would mean adding registry
//     bookkeeping to ~100+ pre-existing Register(mux *http.ServeMux) methods
//     across 8+ unrelated packages (deploy, domainmap, contract, runbook,
//     agent, context, kanban, rag, ...) — a large, high-risk, out-of-scope
//     diff for this task, or else reflecting into unexported stdlib fields,
//     which is fragile across Go versions.
//   - The alternative of trusting the hand-maintained *_TOOL_COUNT /
//     PROFILE_TOOL_COUNTS literals in ukar-mcp/src/profiles.ts is exactly the
//     drift this audit exists to catch (see its "all: 392" comment trail of
//     manual bumps) — so this tool parses the actual registerTool(...) call
//     sites instead of trusting any maintained counter.
package oracleaudit

import (
	"context"
	"fmt"
	"math"
	"sort"
)

// Report is the JSON-serializable output of a coverage audit run.
type Report struct {
	ToolsTotal         int                 `json:"tools_total"`
	ToolsDocumentadas  int                 `json:"tools_documentadas"`
	CoberturaPct       float64             `json:"cobertura_pct"`
	ToolsSemGuide      []string            `json:"tools_sem_guide"`
	RelatedToolsMortos map[string][]string `json:"related_tools_mortos"`
	GuidesForaDoRAG    []string            `json:"guides_fora_do_rag"`
}

// CoverageAudit computes the tool/guide coverage set-diff.
type CoverageAudit struct {
	tools      ToolNameSource
	guides     GuideRelatedToolsSource
	violations GuideViolationsSource   // optional
	primary    GuidePrimaryToolsSource // optional
}

// NewCoverageAudit wires a CoverageAudit. violations and primary may both be
// nil — nil violations yields an empty guides_fora_do_rag[]; nil primary
// disables self-documentation matching (orphan/umbrella guides without
// related_tools then still count as undocumented, matching prior behavior).
func NewCoverageAudit(tools ToolNameSource, guides GuideRelatedToolsSource, violations GuideViolationsSource, primary GuidePrimaryToolsSource) *CoverageAudit {
	return &CoverageAudit{tools: tools, guides: guides, violations: violations, primary: primary}
}

// Audit runs the full coverage computation: normalizes every tool name and
// every guide's related_tools entry, then diffs the two sets.
//
//   - tools_sem_guide: real tools with no guide referencing them (by any alias)
//   - related_tools_mortos: per-guide related_tools entries that don't match
//     any real tool (stale names — renamed/removed tools, typos)
//   - guides_fora_do_rag: guides on disk excluded from the RAG index by
//     schema violations (never contribute related_tools at all)
func (a *CoverageAudit) Audit(ctx context.Context) (Report, error) {
	toolNames, err := a.tools.ListToolNames(ctx)
	if err != nil {
		return Report{}, fmt.Errorf("oracleaudit: list tool names: %w", err)
	}
	guideRelated, err := a.guides.ListGuideRelatedTools(ctx)
	if err != nil {
		return Report{}, fmt.Errorf("oracleaudit: list guide related_tools: %w", err)
	}

	// normTools maps normalized name -> canonical (as-registered) name.
	normTools := make(map[string]string, len(toolNames))
	for _, t := range toolNames {
		normTools[NormalizeToolName(t)] = t
	}

	documented := make(map[string]bool, len(normTools))
	deadByGuide := make(map[string][]string)

	for guide, related := range guideRelated {
		for _, rt := range related {
			norm := NormalizeToolName(rt)
			if _, ok := normTools[norm]; ok {
				documented[norm] = true
			} else {
				deadByGuide[guide] = append(deadByGuide[guide], rt)
			}
		}
	}
	for guide := range deadByGuide {
		sort.Strings(deadByGuide[guide])
	}

	// Self-documentation: a guide's own H2 section headings name its primary
	// tool(s) independent of any related_tools frontmatter declaration. This
	// closes the false-negative gap for orphan single-tool guides and
	// umbrella guides that never declare related_tools at all. Unmatched
	// self-names are never reported as related_tools_mortos — that field
	// audits only explicit related_tools declarations, not self-headings.
	if a.primary != nil {
		guidePrimary, err := a.primary.ListGuidePrimaryTools(ctx)
		if err != nil {
			return Report{}, fmt.Errorf("oracleaudit: list guide primary tools: %w", err)
		}
		for _, primaries := range guidePrimary {
			for _, pt := range primaries {
				norm := NormalizeToolName(pt)
				if _, ok := normTools[norm]; ok {
					documented[norm] = true
					continue
				}
				if fallback, ok := firstHyphenToDot(norm); ok {
					if _, ok := normTools[fallback]; ok {
						documented[fallback] = true
					}
				}
			}
		}
	}

	var semGuide []string
	for norm, canonical := range normTools {
		if !documented[norm] {
			semGuide = append(semGuide, canonical)
		}
	}
	sort.Strings(semGuide)

	var guidesForaDoRAG []string
	if a.violations != nil {
		guidesForaDoRAG, err = a.violations.ListViolatingGuides(ctx)
		if err != nil {
			return Report{}, fmt.Errorf("oracleaudit: list violating guides: %w", err)
		}
	}
	if guidesForaDoRAG == nil {
		guidesForaDoRAG = []string{}
	}
	if semGuide == nil {
		semGuide = []string{}
	}
	if deadByGuide == nil {
		deadByGuide = map[string][]string{}
	}

	total := len(normTools)
	docCount := len(documented)
	pct := 0.0
	if total > 0 {
		pct = math.Round(float64(docCount)/float64(total)*10000) / 100
	}

	return Report{
		ToolsTotal:         total,
		ToolsDocumentadas:  docCount,
		CoberturaPct:       pct,
		ToolsSemGuide:      semGuide,
		RelatedToolsMortos: deadByGuide,
		GuidesForaDoRAG:    guidesForaDoRAG,
	}, nil
}
