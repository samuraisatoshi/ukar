package dmapp

import (
	"bytes"
	"context"
	"html"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/yuin/goldmark"

	"github.com/samuraisatoshi/ukar/internal/domain/cardtask"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// NodeDoc is one kanban item (epic/card/cardtask) correlated to a graph node
// by package-path heuristic, with its description pre-rendered to HTML.
type NodeDoc struct {
	ID    string `json:"id"`
	Type  string `json:"type"` // "epic" | "card" | "cardtask"
	Title string `json:"title"`
	HTML  string `json:"html"`
}

// DocCorrelationOptions configures DocCorrelationService.Annotate.
type DocCorrelationOptions struct {
	// MaxDocsPerNode caps NodeDoc entries per node, ranked by match
	// specificity then recency. Default 10.
	MaxDocsPerNode int
}

// NewDocCorrelationOptions returns opts with zero fields replaced by defaults.
func NewDocCorrelationOptions(opts DocCorrelationOptions) DocCorrelationOptions {
	if opts.MaxDocsPerNode <= 0 {
		opts.MaxDocsPerNode = 10
	}
	return opts
}

// correlatable is one epic/card/cardtask candidate for node correlation.
type correlatable struct {
	id, docType, title, searchText, description string
	updatedAt                                   time.Time
}

// DocCorrelationService links graph nodes to kanban items (epics/cards/
// cardtasks) that mention the node's package path, and renders each match's
// description to HTML for display in the graph's doc modal.
//
// There is no structured card↔package index in UKAR — cards cite paths in
// free-text descriptions, not a queryable field. This is a deliberate,
// documented heuristic (substring match against title+description), not an
// exact index: false positives/negatives are expected. See the oracle guide
// for domainmap.view-export.
//
// Repos are resolved per-workspace via factories (mirroring the
// kanban.CardReaderFactory convention already used at the composition
// root) rather than fixed at construction, so one service instance serves
// every workspace.
type DocCorrelationService struct {
	epicsFor     func(ws string) kanban.EpicRepo
	cardsFor     func(ws string) kanban.CardReader
	cardTasksFor func(ws string) cardtask.CardTaskRepository
	ontoCorr     StructuredCorrelationReader
}

// NewDocCorrelationService returns a DocCorrelationService backed by the
// given per-workspace repo factories.
func NewDocCorrelationService(
	epicsFor func(ws string) kanban.EpicRepo,
	cardsFor func(ws string) kanban.CardReader,
	cardTasksFor func(ws string) cardtask.CardTaskRepository,
) *DocCorrelationService {
	return &DocCorrelationService{epicsFor: epicsFor, cardsFor: cardsFor, cardTasksFor: cardTasksFor}
}

// WithOntologyCorrelation wires structured ontology edge correlation prior to substring fallback.
func (s *DocCorrelationService) WithOntologyCorrelation(r StructuredCorrelationReader) *DocCorrelationService {
	s.ontoCorr = r
	return s
}

// Annotate returns a copy of nodes with Docs/DocsOmitted populated from every
// epic/card/cardtask in ws whose title+description mentions the node's
// package path (or one of its path segments, len >= 3). Never mutates nodes.
func (s *DocCorrelationService) Annotate(ctx context.Context, ws string, nodes []GraphNode, opts DocCorrelationOptions) ([]GraphNode, error) {
	opts = NewDocCorrelationOptions(opts)

	pool, err := s.loadCorrelatables(ctx, ws)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]correlatable, len(pool))
	for _, item := range pool {
		byID[item.id] = item
	}
	var linkedByPkg map[string][]string
	if s.ontoCorr != nil {
		if m, lerr := s.ontoCorr.LinkedDocIDsByPackage(ctx, ws); lerr == nil {
			linkedByPkg = m
		}
	}

	out := make([]GraphNode, len(nodes))
	for i, n := range nodes {
		matched := resolveStructuredCorrelatables(linkedByPkg[n.Pkg], byID)
		if len(matched) == 0 {
			matched = matchCorrelatables(n.Pkg, pool)
		}
		omitted := 0
		if len(matched) > opts.MaxDocsPerNode {
			omitted = len(matched) - opts.MaxDocsPerNode
			matched = matched[:opts.MaxDocsPerNode]
		}
		n.Docs = make([]NodeDoc, 0, len(matched))
		for _, m := range matched {
			n.Docs = append(n.Docs, NodeDoc{ID: m.id, Type: m.docType, Title: m.title, HTML: renderMarkdown(m.description)})
		}
		n.DocsOmitted = omitted
		out[i] = n
	}
	return out, nil
}

func (s *DocCorrelationService) loadCorrelatables(ctx context.Context, ws string) ([]correlatable, error) {
	var pool []correlatable

	epics, err := s.epicsFor(ws).ListEpics(ctx)
	if err != nil {
		return nil, err
	}
	for _, e := range epics {
		pool = append(pool, correlatable{
			id: e.ID, docType: "epic", title: e.Title,
			searchText: e.Title + "\n" + e.Description, description: e.Description,
			updatedAt: e.CreatedAt,
		})
	}

	cards, err := s.cardsFor(ws).ListCards(ctx, kanban.CardFilter{WorkspaceID: ws, IncludeDone: true})
	if err != nil {
		return nil, err
	}
	cardTasks := s.cardTasksFor(ws)
	for _, c := range cards {
		pool = append(pool, correlatable{
			id: c.ID, docType: "card", title: c.Title,
			searchText: c.Title + "\n" + c.Description, description: c.Description,
			updatedAt: c.CreatedAt,
		})

		tasks, err := cardTasks.ListByCard(ctx, c.ID)
		if err != nil {
			return nil, err
		}
		for _, t := range tasks {
			title := t.Contract.Unit.Name
			if title == "" {
				title = t.ID
			}
			desc := t.Contract.CardSummary
			pool = append(pool, correlatable{
				id: t.ID, docType: "cardtask", title: title,
				searchText: title + "\n" + desc, description: desc,
				updatedAt: t.CreatedAt,
			})
		}
	}
	return pool, nil
}

func resolveStructuredCorrelatables(ids []string, byID map[string]correlatable) []correlatable {
	if len(ids) == 0 || len(byID) == 0 {
		return nil
	}
	var out []correlatable
	seen := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		if _, dup := seen[id]; dup {
			continue
		}
		if item, ok := byID[id]; ok {
			seen[id] = struct{}{}
			out = append(out, item)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].updatedAt.After(out[j].updatedAt)
	})
	return out
}

// matchCorrelatables returns every item in pool whose searchText mentions
// pkg — either the full truncated directory string (most specific), or just
// its last path segment as a fallback (e.g. "kanban" for
// "internal/app/kanban") — ranked by match specificity (longest matched
// substring) descending, then by recency descending.
//
// Only the LAST segment is tried as a fallback, not every "/"-separated
// segment: leading segments like "internal" or "app" are shared by most of
// the codebase and match almost any card description, which would swamp
// every node with irrelevant docs. The last segment is usually the most
// discriminating one available short of the full path.
func matchCorrelatables(pkg string, pool []correlatable) []correlatable {
	base := path.Base(pkg)

	type scored struct {
		item        correlatable
		specificity int
	}
	var results []scored
	for _, item := range pool {
		best := 0
		switch {
		case strings.Contains(item.searchText, pkg):
			best = len(pkg)
		case len(base) >= 3 && strings.Contains(item.searchText, base):
			best = len(base)
		}
		if best > 0 {
			results = append(results, scored{item, best})
		}
	}

	sort.SliceStable(results, func(i, j int) bool {
		if results[i].specificity != results[j].specificity {
			return results[i].specificity > results[j].specificity
		}
		return results[i].item.updatedAt.After(results[j].item.updatedAt)
	})

	out := make([]correlatable, len(results))
	for i, r := range results {
		out[i] = r.item
	}
	return out
}

// renderMarkdown converts CommonMark text to HTML via goldmark. Returns an
// empty string for empty input rather than emitting stray wrapper markup.
func renderMarkdown(source string) string {
	if strings.TrimSpace(source) == "" {
		return ""
	}
	var buf bytes.Buffer
	if err := goldmark.Convert([]byte(source), &buf); err != nil {
		// Non-fatal: fall back to the raw (HTML-escaped) text so a rendering
		// bug never blocks the whole export, and never injects unescaped
		// markup into the modal — never silently drop the content though.
		return "<pre>" + html.EscapeString(source) + "</pre>"
	}
	return buf.String()
}
