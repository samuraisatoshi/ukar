package kbapp

import (
	"context"
	"regexp"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// ToolIntegrityPort is the secondary port for RAG similarity search used by
// the tool integrity gate. Implemented by the domainmap RAG adapter.
type ToolIntegrityPort interface {
	QueryByWorkspace(ctx context.Context, query, workspaceID string, k int) ([]domainmap.DomainMapSearchResult, error)
}

const toolOverlapThreshold = float32(0.85)

var (
	// reToolTitle matches feat(mcp) or feat(tool) prefixed card titles and
	// optionally captures a proposed tool name (domain.verb-noun pattern).
	reToolTitle = regexp.MustCompile(`(?i)^feat\((?:mcp|tool)\):\s*(.+)`)
	// reToolName validates the domain.verb-noun convention.
	reToolName = regexp.MustCompile(`^[a-z][a-z0-9]+\.[a-z][a-z0-9]+(?:-[a-z0-9]+)+$`)
	// reLeadingName extracts the first word-like token from the title suffix.
	reLeadingName = regexp.MustCompile(`^([a-z][a-z0-9]*(?:\.[a-z][a-z0-9-]*)?)`)
)

// toolIntegrityGate checks cards of type feat(mcp)/feat(tool) for:
//  1. Functional overlap with existing tools (cosine similarity ≥ 0.85).
//  2. Name convention: proposed tool must follow domain.verb-noun.
type toolIntegrityGate struct {
	rag         ToolIntegrityPort
	workspaceID string
}

type toolIntegrityResult struct {
	advisories  []string
	blockReason string   // non-empty → should save a required gate
	overlapTool string   // matched entity if blocked
}

// check evaluates the gate for a feat(mcp)/feat(tool) card.
// Returns zero value when the card is not a tool card.
func (g *toolIntegrityGate) check(ctx context.Context, c kanban.Card) toolIntegrityResult {
	m := reToolTitle.FindStringSubmatch(c.Title)
	if m == nil {
		return toolIntegrityResult{}
	}
	suffix := strings.TrimSpace(m[1])
	var result toolIntegrityResult

	// 1. Name convention check.
	proposed := extractToolName(suffix)
	if proposed != "" && !reToolName.MatchString(proposed) {
		result.advisories = append(result.advisories,
			"tool name '"+proposed+"' does not follow domain.verb-noun convention (e.g. deploy.manifest-patch)")
	}

	// 2. Similarity check via RAG — skip if no port configured.
	if g.rag == nil {
		return result
	}
	query := buildSearchQuery(c.Title, c.Description)
	hits, err := g.rag.QueryByWorkspace(ctx, query, g.workspaceID, 5)
	if err != nil {
		result.advisories = append(result.advisories, "tool-integrity: RAG search failed (non-blocking): "+err.Error())
		return result
	}
	for _, h := range hits {
		if h.Score >= toolOverlapThreshold {
			result.blockReason = "tool overlap detected (score " + formatScore(h.Score) + "): " + h.EntityID
			result.overlapTool = h.EntityID
			break
		}
	}
	return result
}

// isFeatToolCard returns true when the title signals a new tool card.
func isFeatToolCard(title string) bool {
	return reToolTitle.MatchString(title)
}

// extractToolName attempts to extract the first dot-notation token from the
// title suffix (e.g. "deploy.manifest-patch — description" → "deploy.manifest-patch").
func extractToolName(suffix string) string {
	m := reLeadingName.FindStringSubmatch(suffix)
	if m == nil {
		return ""
	}
	name := m[1]
	if !strings.Contains(name, ".") {
		return ""
	}
	return name
}

// buildSearchQuery constructs the RAG query from title + first 200 chars of description.
func buildSearchQuery(title, description string) string {
	q := title
	if len(description) > 0 {
		cutoff := 200
		if len(description) < cutoff {
			cutoff = len(description)
		}
		q += " " + description[:cutoff]
	}
	return q
}

func formatScore(s float32) string {
	// Simple 2-decimal formatting without fmt import.
	v := int(s * 100)
	return itoa(v/100) + "." + pad2(v%100)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	b := make([]byte, 0, 4)
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}

func pad2(n int) string {
	if n < 10 {
		return "0" + itoa(n)
	}
	return itoa(n)
}
