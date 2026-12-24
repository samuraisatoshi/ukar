package icgapp

import (
	"context"
	"fmt"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// GraphTestResult is the output of TestGraph.
type GraphTestResult struct {
	AssertionsPassed int                `json:"assertions_passed"`
	Warnings         []GraphTestWarning `json:"warnings,omitempty"`
	Failures         []GraphTestFailure `json:"failures,omitempty"`
}

// GraphTestFailure describes a structural invariant violation.
type GraphTestFailure struct {
	Assertion string `json:"assertion"`
	EntityID  string `json:"entity_id,omitempty"`
	Detail    string `json:"detail"`
}

// GraphTestWarning is a non-fatal structural note (e.g. naming convention).
type GraphTestWarning struct {
	Assertion string `json:"assertion"`
	EntityID  string `json:"entity_id,omitempty"`
	Detail    string `json:"detail"`
}

// TestGraph runs structural assertions on the ICG graph for the given env.
// No external I/O (no GCP, no Terraform). Returns failures + warnings.
func (s *Service) TestGraph(ctx context.Context, workspaceID, env string) (GraphTestResult, error) {
	if err := requireWorkspaceID(workspaceID); err != nil {
		return GraphTestResult{}, err
	}
	entities, err := s.store.ListEntities(ctx, workspaceID, env, "", "")
	if err != nil {
		return GraphTestResult{}, fmt.Errorf("icg.test-graph: list entities: %w", err)
	}
	edges, err := s.store.ListEdgesByEnv(ctx, workspaceID, env)
	if err != nil {
		return GraphTestResult{}, fmt.Errorf("icg.test-graph: list edges: %w", err)
	}
	relationTypes, err := s.store.ListRelationTypes(ctx)
	if err != nil {
		return GraphTestResult{}, fmt.Errorf("icg.test-graph: list relation types: %w", err)
	}

	var failures []GraphTestFailure
	var warnings []GraphTestWarning

	byID := make(map[string]icg.Entity, len(entities))
	for _, e := range entities {
		byID[e.ID] = e
	}
	rtSet := make(map[string]struct{}, len(relationTypes))
	for _, rt := range relationTypes {
		rtSet[rt.ID] = struct{}{}
	}

	adjAll := make(map[string][]icg.Edge, len(entities))
	usesEdges := make(map[string][]string, len(entities))
	for _, e := range edges {
		adjAll[e.FromID] = append(adjAll[e.FromID], e)
		if e.RelationType == "uses" {
			if to, ok := byID[e.ToID]; ok && to.TypeID == "service_account" {
				usesEdges[e.FromID] = append(usesEdges[e.FromID], e.ToID)
			}
		}
	}

	passed := 0

	// A1: every service has parent_id pointing to a project entity.
	a1Fail := false
	for _, e := range entities {
		if e.TypeID != "service" {
			continue
		}
		if e.ParentID == "" {
			failures = append(failures, GraphTestFailure{Assertion: "parent-project", EntityID: e.ID, Detail: "service has no parent_id"})
			a1Fail = true
			continue
		}
		parent, ok := byID[e.ParentID]
		if !ok {
			failures = append(failures, GraphTestFailure{Assertion: "parent-project", EntityID: e.ID, Detail: fmt.Sprintf("parent_id=%q not found in graph", e.ParentID)})
			a1Fail = true
			continue
		}
		if parent.TypeID != "project" {
			failures = append(failures, GraphTestFailure{Assertion: "parent-project", EntityID: e.ID, Detail: fmt.Sprintf("parent %q has type_id=%q, expected project", e.ParentID, parent.TypeID)})
			a1Fail = true
		}
	}
	if !a1Fail {
		passed++
	}

	// A2: every service has a uses edge to a service_account entity.
	a2Fail := false
	for _, e := range entities {
		if e.TypeID != "service" {
			continue
		}
		if len(usesEdges[e.ID]) == 0 {
			failures = append(failures, GraphTestFailure{Assertion: "uses-service-account", EntityID: e.ID, Detail: "no edge uses->service_account found"})
			a2Fail = true
		}
	}
	if !a2Fail {
		passed++
	}

	// A3: no entity has parent_id pointing to a different-env entity.
	a3Fail := false
	for _, e := range entities {
		if e.ParentID == "" {
			continue
		}
		parent, ok := byID[e.ParentID]
		if !ok {
			continue
		}
		if parent.Env != "" && parent.Env != e.Env {
			failures = append(failures, GraphTestFailure{Assertion: "no-cross-env-parent", EntityID: e.ID, Detail: fmt.Sprintf("parent %q is env=%q, entity is env=%q", e.ParentID, parent.Env, e.Env)})
			a3Fail = true
		}
	}
	if !a3Fail {
		passed++
	}

	// A4: all edge relation_types must be registered.
	a4Fail := false
	for _, edge := range edges {
		if _, ok := rtSet[edge.RelationType]; !ok {
			failures = append(failures, GraphTestFailure{Assertion: "valid-relation-types", EntityID: edge.FromID, Detail: fmt.Sprintf("edge %s->%s uses unknown relation_type=%q", edge.FromID, edge.ToID, edge.RelationType)})
			a4Fail = true
		}
	}
	if !a4Fail {
		passed++
	}

	// A5: no cycles in graph edges (DFS).
	cycleNodes := graphFindCycles(adjAll)
	if len(cycleNodes) > 0 {
		failures = append(failures, GraphTestFailure{Assertion: "no-cycles", Detail: fmt.Sprintf("cycle detected involving nodes: %s", strings.Join(cycleNodes, ", "))})
	} else {
		passed++
	}

	// A6 (warning only): naming-convention — entities without env token in name.
	for _, e := range entities {
		if env != "" && !strings.Contains(strings.ToLower(e.Name), strings.ToLower(env)) {
			warnings = append(warnings, GraphTestWarning{Assertion: "naming-convention", EntityID: e.ID, Detail: fmt.Sprintf("name=%q does not contain env token %q", e.Name, env)})
		}
	}
	passed++

	return GraphTestResult{AssertionsPassed: passed, Warnings: warnings, Failures: failures}, nil
}

// graphFindCycles detects cycles via DFS; returns node IDs involved in any cycle.
func graphFindCycles(adj map[string][]icg.Edge) []string {
	visited := make(map[string]bool)
	inStack := make(map[string]bool)
	cycleSet := make(map[string]struct{})

	var dfs func(node string)
	dfs = func(node string) {
		visited[node] = true
		inStack[node] = true
		for _, edge := range adj[node] {
			next := edge.ToID
			if !visited[next] {
				dfs(next)
			} else if inStack[next] {
				cycleSet[node] = struct{}{}
				cycleSet[next] = struct{}{}
			}
		}
		inStack[node] = false
	}

	for node := range adj {
		if !visited[node] {
			dfs(node)
		}
	}

	result := make([]string, 0, len(cycleSet))
	for n := range cycleSet {
		result = append(result, n)
	}
	return result
}
