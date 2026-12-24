package workspacehealth

// HealthStatus is the overall health of a workspace or probe result.
type HealthStatus string

const (
	StatusHealthy  HealthStatus = "HEALTHY"
	StatusDegraded HealthStatus = "DEGRADED"
	StatusUnknown  HealthStatus = "UNKNOWN"
)

// WorkspaceNode is a value object representing a workspace vertex in the
// dependency graph. It carries just enough information for health display.
type WorkspaceNode struct {
	ID     string
	Name   string
	Status HealthStatus
}

// DependencyEdge is a directed edge from → to in the workspace dependency graph.
// Semantics: the workspace at From depends on the workspace at To.
type DependencyEdge struct {
	FromID string
	ToID   string
}

// DependencyGraph is the aggregate root for the workspace dependency topology.
// It holds all nodes and edges in memory and exposes cycle-safe traversal.
// Instances are rebuilt from the repository on each request (stateless aggregate).
type DependencyGraph struct {
	nodes map[string]WorkspaceNode
	// adj maps fromID → set of toIDs (outbound edges: "from depends on to")
	adj map[string]map[string]struct{}
}

// NewDependencyGraph constructs an empty DependencyGraph.
func NewDependencyGraph() *DependencyGraph {
	return &DependencyGraph{
		nodes: make(map[string]WorkspaceNode),
		adj:   make(map[string]map[string]struct{}),
	}
}

// AddNode registers a workspace node. Idempotent.
func (g *DependencyGraph) AddNode(n WorkspaceNode) {
	g.nodes[n.ID] = n
}

// AddEdge adds a directed dependency (from → to). Returns ErrSelfDependency if
// from == to, or ErrCyclicDependency if the edge would create a cycle.
func (g *DependencyGraph) AddEdge(from, to string) error {
	if from == to {
		return ErrSelfDependency
	}
	// Cycle check: would adding from→to create a path to→from?
	if g.reachable(to, from) {
		return ErrCyclicDependency
	}
	if g.adj[from] == nil {
		g.adj[from] = make(map[string]struct{})
	}
	g.adj[from][to] = struct{}{}
	return nil
}

// Dependencies returns the nodes this workspace directly or transitively
// depends on (upstream), i.e. follows outbound edges from wsID.
func (g *DependencyGraph) Dependencies(wsID string) []WorkspaceNode {
	visited := make(map[string]bool)
	g.dfsOutbound(wsID, visited)
	delete(visited, wsID) // exclude self

	out := make([]WorkspaceNode, 0, len(visited))
	for id := range visited {
		if n, ok := g.nodes[id]; ok {
			out = append(out, n)
		} else {
			out = append(out, WorkspaceNode{ID: id, Status: StatusUnknown})
		}
	}
	return out
}

// Dependents returns the nodes that depend on this workspace (downstream),
// i.e. workspaces that have an outbound edge pointing to wsID.
func (g *DependencyGraph) Dependents(wsID string) []WorkspaceNode {
	visited := make(map[string]bool)
	g.dfsInbound(wsID, visited)
	delete(visited, wsID)

	out := make([]WorkspaceNode, 0, len(visited))
	for id := range visited {
		if n, ok := g.nodes[id]; ok {
			out = append(out, n)
		} else {
			out = append(out, WorkspaceNode{ID: id, Status: StatusUnknown})
		}
	}
	return out
}

// Edges returns all edges in the graph.
func (g *DependencyGraph) Edges() []DependencyEdge {
	var out []DependencyEdge
	for from, tos := range g.adj {
		for to := range tos {
			out = append(out, DependencyEdge{FromID: from, ToID: to})
		}
	}
	return out
}

// reachable returns true if there is a directed path from src to dst.
func (g *DependencyGraph) reachable(src, dst string) bool {
	visited := make(map[string]bool)
	return g.dfsReach(src, dst, visited)
}

func (g *DependencyGraph) dfsReach(cur, dst string, visited map[string]bool) bool {
	if cur == dst {
		return true
	}
	if visited[cur] {
		return false
	}
	visited[cur] = true
	for next := range g.adj[cur] {
		if g.dfsReach(next, dst, visited) {
			return true
		}
	}
	return false
}

func (g *DependencyGraph) dfsOutbound(cur string, visited map[string]bool) {
	if visited[cur] {
		return
	}
	visited[cur] = true
	for next := range g.adj[cur] {
		g.dfsOutbound(next, visited)
	}
}

func (g *DependencyGraph) dfsInbound(target string, visited map[string]bool) {
	visited[target] = true
	// build reverse adj on the fly
	for from, tos := range g.adj {
		if _, ok := tos[target]; ok && !visited[from] {
			g.dfsInbound(from, visited)
		}
	}
}
