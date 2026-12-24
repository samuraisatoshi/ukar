package dmapp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// OntologyRAGNode is the bounded projection of an ontology node indexed for
// semantic and hybrid retrieval.
type OntologyRAGNode struct {
	ID           string
	WorkspaceID  string
	Kind         string
	Title        string
	Description  string
	Status       string
	Criticality  string
	Capability   string
	RuleIDs      []string
	InvariantIDs []string
	ProblemIDs   []string
}

// OntologyDocSource lists workspace ontology nodes ready for RAG indexing.
type OntologyDocSource interface {
	ListOntologyDocs(ctx context.Context, workspaceID string) ([]OntologyRAGNode, error)
}

// OntologyRAGIndexer builds and indexes deterministic RAG documents for
// ontology nodes alongside code entities.
type OntologyRAGIndexer struct {
	source  OntologyDocSource
	ragPort domainmap.RAGSearchPort
}

// NewOntologyRAGIndexer creates an indexer backed by source and ragPort.
func NewOntologyRAGIndexer(source OntologyDocSource, ragPort domainmap.RAGSearchPort) *OntologyRAGIndexer {
	return &OntologyRAGIndexer{source: source, ragPort: ragPort}
}

// BuildDocs converts ontology nodes into deterministic RAGIndexDocs.
func (idx *OntologyRAGIndexer) BuildDocs(workspaceID string, nodes []OntologyRAGNode) []domainmap.RAGIndexDoc {
	sorted := append([]OntologyRAGNode(nil), nodes...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].ID < sorted[j].ID })

	docs := make([]domainmap.RAGIndexDoc, 0, len(sorted))
	for _, n := range sorted {
		if n.ID == "" {
			continue
		}
		var b strings.Builder
		fmt.Fprintf(&b, "%s %s: %s", n.Kind, n.ID, strings.TrimSpace(n.Title))
		if desc := strings.TrimSpace(n.Description); desc != "" {
			b.WriteString(" — ")
			b.WriteString(desc)
		}
		if n.Status != "" || n.Criticality != "" {
			fmt.Fprintf(&b, " [status: %s, criticality: %s]", n.Status, n.Criticality)
		}
		content := b.String()
		sum := sha256.Sum256([]byte(content))
		fullHash := hex.EncodeToString(sum[:])

		ws := n.WorkspaceID
		if ws == "" {
			ws = workspaceID
		}
		tags := map[string]string{
			"domain_map":             "true",
			"onto_node_id":           n.ID,
			"onto_kind":              n.Kind,
			"workspace_id":           ws,
			"content_hash":           fullHash,
			domainmap.DocRevisionTag: fullHash[:16],
		}
		if n.Capability != "" {
			tags["capability"] = n.Capability
		}
		if len(n.RuleIDs) > 0 {
			tags["rule_ids"] = joinSortedUnique(n.RuleIDs)
		}
		if len(n.InvariantIDs) > 0 {
			tags["invariant_ids"] = joinSortedUnique(n.InvariantIDs)
		}
		if len(n.ProblemIDs) > 0 {
			tags["problem_ids"] = joinSortedUnique(n.ProblemIDs)
		}
		docs = append(docs, domainmap.RAGIndexDoc{
			ID:      "onto:" + n.ID,
			Content: content,
			Tags:    tags,
		})
	}
	return docs
}

// IndexNodes indexes all workspace ontology nodes when nodeIDs is empty, or
// only the listed nodeIDs otherwise. Returns the number of indexed documents.
func (idx *OntologyRAGIndexer) IndexNodes(ctx context.Context, workspaceID string, nodeIDs []string) (int, error) {
	if idx == nil || idx.source == nil || idx.ragPort == nil || workspaceID == "" {
		return 0, nil
	}
	nodes, err := idx.source.ListOntologyDocs(ctx, workspaceID)
	if err != nil {
		return 0, fmt.Errorf("ontology rag index: list nodes: %w", err)
	}
	if len(nodeIDs) > 0 {
		want := make(map[string]struct{}, len(nodeIDs))
		for _, id := range nodeIDs {
			if id != "" {
				want[id] = struct{}{}
			}
		}
		filtered := make([]OntologyRAGNode, 0, len(want))
		for _, n := range nodes {
			if _, ok := want[n.ID]; ok {
				filtered = append(filtered, n)
			}
		}
		nodes = filtered
	}
	docs := idx.BuildDocs(workspaceID, nodes)
	if len(docs) == 0 {
		return 0, nil
	}
	for start := 0; start < len(docs); start += ragIndexBatchSize {
		end := min(start+ragIndexBatchSize, len(docs))
		if err := idx.ragPort.IndexDocsBatch(ctx, docs[start:end]); err != nil {
			return 0, fmt.Errorf("ontology rag index: batch [%d:%d]: %w", start, end, err)
		}
	}
	return len(docs), nil
}

func joinSortedUnique(in []string) string {
	if len(in) == 0 {
		return ""
	}
	cp := append([]string(nil), in...)
	sort.Strings(cp)
	kept := cp[:1]
	for _, s := range cp[1:] {
		if s != kept[len(kept)-1] {
			kept = append(kept, s)
		}
	}
	return strings.Join(kept, ",")
}
