package secsurface

// attack_path.go — bounded search for paths from a public entry to a data asset with no auth step (CD-SECSURF-ATTACK-PATHS).
// Same walk rule as the domain map blast radius: breadth first, each node expanded once, a depth limit.

import (
	"fmt"
	"sort"
)

// MaxAttackPathDepth is the largest depth limit a check can ask for.
const MaxAttackPathDepth = 32

// PathNode is the role of one node. A node with no role is a plain hop.
type PathNode struct {
	Entry bool // a public entry point
	Sink  bool // a data asset
	Auth  bool // an auth step: the walk never goes through it
}

// PathGraph is a directed graph. Edges may name a node that Nodes does not hold: it is a plain hop.
type PathGraph struct {
	Nodes map[string]PathNode
	Edges map[string][]string
}

// AttackPath is the shortest open path from an entry to one sink, entry first.
type AttackPath struct {
	Entry string
	Sink  string
	Nodes []string
}

// PathSearch is the result of one entry. Truncated is true when the depth limit stopped the walk.
type PathSearch struct {
	Entry     string
	Paths     []AttackPath
	Truncated bool
}

// FindAttackPaths walks from each entry, sorted. An auth entry has no path.
func FindAttackPaths(g PathGraph, maxDepth int) ([]PathSearch, error) {
	if maxDepth < 1 || maxDepth > MaxAttackPathDepth {
		return nil, fmt.Errorf("attack path: max depth %d is outside 1..%d", maxDepth, MaxAttackPathDepth)
	}
	var entries []string
	for id, n := range g.Nodes {
		if n.Entry {
			entries = append(entries, id)
		}
	}
	sort.Strings(entries)
	out := make([]PathSearch, 0, len(entries))
	for _, e := range entries {
		out = append(out, g.walk(e, maxDepth))
	}
	return out, nil
}

func (g PathGraph) walk(entry string, maxDepth int) PathSearch {
	res := PathSearch{Entry: entry}
	if g.Nodes[entry].Auth {
		return res
	}
	parent := map[string]string{}
	visited := map[string]bool{entry: true}
	if g.Nodes[entry].Sink {
		res.Paths = append(res.Paths, AttackPath{Entry: entry, Sink: entry, Nodes: []string{entry}})
	}
	frontier := []string{entry}
	for depth := 1; len(frontier) > 0; depth++ {
		var next []string
		for _, n := range frontier {
			for _, m := range g.neighbors(n) {
				if visited[m] {
					continue
				}
				if depth > maxDepth {
					res.Truncated = res.Truncated || !g.Nodes[m].Auth
					continue
				}
				visited[m], parent[m] = true, n
				node := g.Nodes[m]
				if node.Auth {
					continue
				}
				if node.Sink {
					res.Paths = append(res.Paths, AttackPath{Entry: entry, Sink: m, Nodes: pathTo(parent, entry, m)})
				}
				next = append(next, m)
			}
		}
		if depth > maxDepth {
			break
		}
		frontier = next
	}
	sort.Slice(res.Paths, func(i, j int) bool { return res.Paths[i].Sink < res.Paths[j].Sink })
	return res
}

func (g PathGraph) neighbors(n string) []string {
	ns := append([]string(nil), g.Edges[n]...)
	sort.Strings(ns)
	return ns
}

func pathTo(parent map[string]string, entry, sink string) []string {
	p := []string{sink}
	for n := sink; n != entry; {
		n = parent[n]
		p = append(p, n)
	}
	for i, j := 0, len(p)-1; i < j; i, j = i+1, j-1 {
		p[i], p[j] = p[j], p[i]
	}
	return p
}
