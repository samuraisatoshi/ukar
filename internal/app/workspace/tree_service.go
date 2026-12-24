package workspace

import (
	"context"
	"log/slog"

	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

const maxTreeDepth = 10

// Node is a workspace with its recursive component children.
type Node struct {
	WS       *workspace.Workspace
	Children []*Node
}

// BuildTree assembles the full workspace hierarchy.
// Roots are workspaces that appear as no other workspace's component.
// The DepType "component" encodes the orchestrator→component relationship:
// SourceID is the orchestrator, TargetID is the component.
func (s *WorkspaceService) BuildTree(ctx context.Context) ([]*Node, error) {
	all, err := s.repo.List(ctx, "")
	if err != nil {
		return nil, err
	}

	// Index by ID.
	byID := make(map[string]*workspace.Workspace, len(all))
	for _, w := range all {
		byID[w.ID.String()] = w
	}

	// Collect all component edges: parent → []children
	children := make(map[string][]string)
	hasParent := make(map[string]bool)

	for _, w := range all {
		deps, err := s.depRepo.FindDeps(ctx, w.ID.String())
		if err != nil {
			continue
		}
		for _, d := range deps {
			if d.DepType == "component" {
				children[d.SourceID] = append(children[d.SourceID], d.TargetID)
				hasParent[d.TargetID] = true
			}
		}
	}

	// Roots: workspaces with no parent.
	var roots []*Node
	for _, w := range all {
		if !hasParent[w.ID.String()] {
			roots = append(roots, buildNode(w, children, byID, 0))
		}
	}

	return roots, nil
}

func buildNode(w *workspace.Workspace, children map[string][]string, byID map[string]*workspace.Workspace, depth int) *Node {
	node := &Node{WS: w}
	if depth >= maxTreeDepth {
		slog.Warn("workspace tree: max depth reached — possible cycle", "id", w.ID.String())
		return node
	}
	for _, childID := range children[w.ID.String()] {
		child, ok := byID[childID]
		if !ok {
			continue
		}
		node.Children = append(node.Children, buildNode(child, children, byID, depth+1))
	}
	return node
}
