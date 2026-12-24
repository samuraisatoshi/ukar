package dmapp

import (
	"context"
	"path"
	"sort"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// GraphExportOptions configures GraphExportService.BuildGraph. Zero values
// are replaced with defaults by NewGraphExportOptions.
type GraphExportOptions struct {
	// MaxNodes caps the number of package-nodes included, selected by
	// entity count descending. Default 80.
	MaxNodes int
	// ClusterDepth is the number of leading path segments used to derive a
	// node's cluster group (e.g. depth 2 on "internal/app/kanban" →
	// "internal/app"). Default 2.
	ClusterDepth int
}

// NewGraphExportOptions returns opts with zero fields replaced by defaults.
func NewGraphExportOptions(opts GraphExportOptions) GraphExportOptions {
	if opts.MaxNodes <= 0 {
		opts.MaxNodes = 80
	}
	if opts.ClusterDepth <= 0 {
		opts.ClusterDepth = 2
	}
	return opts
}

// GraphNode is one package-level node in the exported graph — entities are
// aggregated by the directory of CodeEntity.File.
type GraphNode struct {
	ID    string `json:"id"`
	Pkg   string `json:"pkg"`
	Label string `json:"label"`
	Count int    `json:"count"`
	Group string `json:"group"`

	// Docs and DocsOmitted are populated by DocCorrelationService.Annotate —
	// zero-value (nil, 0) until that pass runs.
	Docs        []NodeDoc `json:"docs,omitempty"`
	DocsOmitted int       `json:"docs_omitted,omitempty"`

	// Git is populated by the git-history collection pass — nil until then.
	Git *NodeGit `json:"git,omitempty"`
}

// GraphEdge is one aggregated package-to-package relation. Weight counts the
// underlying entity-level relations collapsed into this edge; Kind is the
// domainmap.RelationKind string. Self-loops (same package on both ends) are
// excluded — they don't cross a package boundary.
type GraphEdge struct {
	Source string `json:"source"`
	Target string `json:"target"`
	Weight int    `json:"weight"`
	Kind   string `json:"kind"`
}

// GraphData is the full aggregated graph handed to the domainmap_graph.html
// template (as the __GRAPH_DATA__ JSON payload).
type GraphData struct {
	Nodes []GraphNode `json:"nodes"`
	Edges []GraphEdge `json:"edges"`
}

// NodeGit is a node's git commit history, populated by GitHistoryService.
// Defined here (not graph_git_history.go) so GraphNode can reference it
// without a forward-declaration cycle.
type NodeGit struct {
	Commits []GitCommit `json:"commits"`
	Omitted int         `json:"omitted,omitempty"`
}

// GitCommit is one commit touching a node's package directory.
type GitCommit struct {
	Hash    string   `json:"hash"`
	Parents []string `json:"parents"`
	Author  string   `json:"author"`
	Date    string   `json:"date"`
	Message string   `json:"message"`
}

// GraphExportService builds the package-level graph consumed by
// domainmap.view-export. Dependency Inversion: it depends only on the
// domainmap.EntityReader/RelationReader ports, never a concrete adapter or
// raw SQL — the same ports ImpactService/ReportService already use.
type GraphExportService struct {
	entities  domainmap.EntityReader
	relations domainmap.RelationReader
}

// NewGraphExportService returns a GraphExportService backed by entities/relations.
func NewGraphExportService(entities domainmap.EntityReader, relations domainmap.RelationReader) *GraphExportService {
	return &GraphExportService{entities: entities, relations: relations}
}

// BuildGraph aggregates every CodeEntity/Relation in ws into a package-level
// GraphData: nodes are directories (of CodeEntity.File) with at least one
// entity, ranked by entity count and truncated to opts.MaxNodes; edges are
// relations between two DIFFERENT selected package-nodes, aggregated by
// (source, target, kind) with Weight = number of underlying relations.
func (s *GraphExportService) BuildGraph(ctx context.Context, ws string, opts GraphExportOptions) (GraphData, error) {
	opts = NewGraphExportOptions(opts)

	entities, err := s.entities.List(ctx, ws)
	if err != nil {
		return GraphData{}, err
	}
	relations, err := s.relations.List(ctx, ws)
	if err != nil {
		return GraphData{}, err
	}

	pkgCount := make(map[string]int)
	fqnToPkg := make(map[string]string, len(entities))
	for _, e := range entities {
		if e.Kind == domainmap.EntityKindPackage {
			continue // its file is the package folder, not a file in the folder
		}
		pkg := packageOf(e.File)
		if pkg == "" {
			continue
		}
		fqnToPkg[e.FQN] = pkg
		pkgCount[pkg]++
	}

	selected := topNPackages(pkgCount, opts.MaxNodes)

	nodes := make([]GraphNode, 0, len(selected))
	for _, pkg := range selected {
		nodes = append(nodes, GraphNode{
			ID:    pkg,
			Pkg:   pkg,
			Label: path.Base(pkg),
			Count: pkgCount[pkg],
			Group: truncatePath(pkg, opts.ClusterDepth),
		})
	}
	sort.Slice(nodes, func(i, j int) bool { return nodes[i].ID < nodes[j].ID })

	inSelected := make(map[string]bool, len(selected))
	for _, pkg := range selected {
		inSelected[pkg] = true
	}

	type edgeKey struct{ from, to, kind string }
	edgeWeight := make(map[edgeKey]int)
	for _, r := range relations {
		fromPkg, toPkg := fqnToPkg[r.From], fqnToPkg[r.To]
		if fromPkg == "" || toPkg == "" || fromPkg == toPkg {
			continue
		}
		if !inSelected[fromPkg] || !inSelected[toPkg] {
			continue
		}
		edgeWeight[edgeKey{fromPkg, toPkg, string(r.Kind)}]++
	}

	edges := make([]GraphEdge, 0, len(edgeWeight))
	for k, w := range edgeWeight {
		edges = append(edges, GraphEdge{Source: k.from, Target: k.to, Weight: w, Kind: k.kind})
	}
	sort.Slice(edges, func(i, j int) bool {
		if edges[i].Source != edges[j].Source {
			return edges[i].Source < edges[j].Source
		}
		if edges[i].Target != edges[j].Target {
			return edges[i].Target < edges[j].Target
		}
		return edges[i].Kind < edges[j].Kind
	})

	return GraphData{Nodes: nodes, Edges: edges}, nil
}

// packageOf returns the directory of file, using forward slashes regardless
// of platform (domain-map paths are always stored slash-separated). Returns
// "" for an empty file (never a real package).
func packageOf(file string) string {
	if file == "" {
		return ""
	}
	clean := strings.TrimPrefix(strings.ReplaceAll(file, "\\", "/"), "./")
	dir := path.Dir(clean)
	if dir == "." {
		return ""
	}
	return dir
}

// truncatePath returns the first depth segments of pkg (slash-separated).
// Returns pkg unchanged when it has depth or fewer segments.
func truncatePath(pkg string, depth int) string {
	segments := strings.Split(pkg, "/")
	if len(segments) <= depth {
		return pkg
	}
	return strings.Join(segments[:depth], "/")
}

// topNPackages returns the keys of counts sorted by count descending (ties
// broken alphabetically for determinism), truncated to n.
func topNPackages(counts map[string]int, n int) []string {
	pkgs := make([]string, 0, len(counts))
	for pkg := range counts {
		pkgs = append(pkgs, pkg)
	}
	sort.Slice(pkgs, func(i, j int) bool {
		if counts[pkgs[i]] != counts[pkgs[j]] {
			return counts[pkgs[i]] > counts[pkgs[j]]
		}
		return pkgs[i] < pkgs[j]
	})
	if len(pkgs) > n {
		pkgs = pkgs[:n]
	}
	return pkgs
}
