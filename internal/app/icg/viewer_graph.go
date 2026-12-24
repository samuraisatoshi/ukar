package icgapp

import (
	"encoding/json"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// IcgGraphNode is one entity in the ICG viewer's node-level graph.
type IcgGraphNode struct {
	ID               string          `json:"id"`
	Name             string          `json:"name"`
	TypeID           string          `json:"type_id"`
	Category         string          `json:"category"`
	Env              string          `json:"env"`
	ComplianceStatus string          `json:"compliance_status"`
	ConsoleURL       string          `json:"console_url,omitempty"`
	HasConsoleURL    bool            `json:"has_console_url"`
	Metadata         json.RawMessage `json:"metadata,omitempty"`
}

// IcgGraphEdge is one relation between two entities, at node level.
type IcgGraphEdge struct {
	Source       string `json:"source"`
	Target       string `json:"target"`
	RelationType string `json:"relation_type"`
}

// IcgCategoryNode is one taxonomy group (Category output) present in the
// graph, with the count of member entities — the viewer's grouped view.
type IcgCategoryNode struct {
	Category string `json:"category"`
	Count    int    `json:"count"`
}

// IcgCategoryEdge aggregates every node-level edge crossing two categories
// into one weighted edge — same collapsing convention already used by
// dmapp.topologyToGraphData for workspace-level edges.
type IcgCategoryEdge struct {
	Source string `json:"source"`
	Target string `json:"target"`
	Weight int    `json:"weight"`
}

// IcgGraphData is the full payload handed to the icg_graph.html template —
// both the node-level and category-level views, computed together so the
// exported page can toggle between them client-side without a server
// round-trip.
type IcgGraphData struct {
	Env             string                          `json:"env"`
	Nodes           []IcgGraphNode                  `json:"nodes"`
	Edges           []IcgGraphEdge                  `json:"edges"`
	Categories      []IcgCategoryNode               `json:"categories"`
	CategoryEdges   []IcgCategoryEdge               `json:"category_edges"`
	AttributeSchema map[string]AttributeSchemaEntry `json:"attribute_schema"`
}

// BuildIcgGraphData transforms an icg.Graph (as returned by
// Service.GraphView) into the viewer's IcgGraphData. Pure function — no I/O,
// fully deterministic, safe to unit test without a store or template.
func BuildIcgGraphData(g icg.Graph) IcgGraphData {
	nodes := make([]IcgGraphNode, 0, len(g.Entities))
	categoryOf := make(map[string]string, len(g.Entities)) // entity ID -> category
	attributeSchema := make(map[string]AttributeSchemaEntry)
	for _, e := range g.Entities {
		cat := Category(e.TypeID)
		categoryOf[e.ID] = cat
		if _, ok := attributeSchema[e.TypeID]; !ok {
			attributeSchema[e.TypeID] = AttributeSchema(e.TypeID)
		}
		url, ok := ConsoleURL(e.TypeID, e.Metadata, e.Name)
		nodes = append(nodes, IcgGraphNode{
			ID: e.ID, Name: e.Name, TypeID: e.TypeID, Category: cat, Env: e.Env,
			ComplianceStatus: string(e.ComplianceStatus), ConsoleURL: url, HasConsoleURL: ok,
			Metadata: e.Metadata,
		})
	}

	edges := make([]IcgGraphEdge, 0, len(g.Edges))
	catCount := make(map[string]int)
	type catEdgeKey struct{ source, target string }
	catWeight := make(map[catEdgeKey]int)
	catEdgeOrder := make([]catEdgeKey, 0)
	for _, cat := range categoryOf {
		catCount[cat]++
	}
	for _, e := range g.Edges {
		edges = append(edges, IcgGraphEdge{Source: e.FromID, Target: e.ToID, RelationType: e.RelationType})

		fromCat, fromOK := categoryOf[e.FromID]
		toCat, toOK := categoryOf[e.ToID]
		if !fromOK || !toOK || fromCat == toCat {
			continue // self-loops within a category don't cross a boundary.
		}
		k := catEdgeKey{fromCat, toCat}
		if catWeight[k] == 0 {
			catEdgeOrder = append(catEdgeOrder, k)
		}
		catWeight[k]++
	}

	categories := make([]IcgCategoryNode, 0, len(catCount))
	for cat, count := range catCount {
		categories = append(categories, IcgCategoryNode{Category: cat, Count: count})
	}
	categoryEdges := make([]IcgCategoryEdge, 0, len(catEdgeOrder))
	for _, k := range catEdgeOrder {
		categoryEdges = append(categoryEdges, IcgCategoryEdge{Source: k.source, Target: k.target, Weight: catWeight[k]})
	}

	return IcgGraphData{
		Env: g.Env, Nodes: nodes, Edges: edges, Categories: categories, CategoryEdges: categoryEdges,
		AttributeSchema: attributeSchema,
	}
}
