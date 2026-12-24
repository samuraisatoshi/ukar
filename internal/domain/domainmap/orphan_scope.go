package domainmap

import (
	"context"
	"errors"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Orphan-layer pruning: rules and decisions live in
// 12-Scope-Docs/CD-DOMAINMAP-ORPHAN-SCOPE-GC.md (Decisions, Terminology).

// ErrPruneConflict reports that the prune could not take its locks in time
// because an analysis of the same workspace was writing; nothing was removed.
var ErrPruneConflict = errors.New("domainmap: orphan-scope prune conflicted with a running analysis")

// ScopeKeyParts splits a ComputeScopeKey key into root, language and mode.
// ok is false for the legacy empty key and for any key without a root.
func ScopeKeyParts(scopeKey string) (root, language string, mode ExtractMode, ok bool) {
	last := strings.LastIndex(scopeKey, "|")
	if last < 0 {
		return "", "", "", false
	}
	head := scopeKey[:last]
	prev := strings.LastIndex(head, "|")
	if prev <= 0 {
		return "", "", "", false
	}
	return head[:prev], head[prev+1:], ExtractMode(scopeKey[last+1:]), true
}

func rootMatchKey(path string) string {
	return strings.ToLower(filepath.Clean(path))
}

// OrphanScopeKeys returns, sorted, the keys of the layers whose root equals
// none of registeredRoots. Layers without a root are never returned.
func OrphanScopeKeys(scopeKeys, registeredRoots []string) []string {
	registered := make(map[string]struct{}, len(registeredRoots))
	for _, p := range registeredRoots {
		if p != "" {
			registered[rootMatchKey(p)] = struct{}{}
		}
	}
	orphans := make([]string, 0, len(scopeKeys))
	for _, key := range scopeKeys {
		root, _, _, ok := ScopeKeyParts(key)
		if !ok {
			continue
		}
		if _, found := registered[rootMatchKey(root)]; !found {
			orphans = append(orphans, key)
		}
	}
	sort.Strings(orphans)
	return orphans
}

// ScopeKeysForRoot returns, sorted, the keys of the layers whose root equals one of
// rootForms, narrowed to language and mode when they are not empty.
func ScopeKeysForRoot(scopeKeys, rootForms []string, language, mode string) []string {
	forms := make(map[string]struct{}, len(rootForms))
	for _, p := range rootForms {
		if p != "" {
			forms[rootMatchKey(p)] = struct{}{}
		}
	}
	keys := make([]string, 0, len(scopeKeys))
	for _, key := range scopeKeys {
		root, lang, m, ok := ScopeKeyParts(key)
		if !ok {
			continue
		}
		if _, found := forms[rootMatchKey(root)]; !found {
			continue
		}
		if (language != "" && lang != language) || (mode != "" && string(m) != mode) {
			continue
		}
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// SameRootPath reports whether any path in a names the same root as any path in b,
// ignoring spelling (trailing slash, ..) and case, like the layer keys do.
func SameRootPath(a, b []string) bool {
	for _, x := range a {
		for _, y := range b {
			if x != "" && y != "" && rootMatchKey(x) == rootMatchKey(y) {
				return true
			}
		}
	}
	return false
}

// ExclusiveLayerFiles maps each orphan layer's key to the files only orphan
// layers list. A file also listed by a surviving layer is never returned; a
// file shared by several orphan layers is returned for the first in key order.
func ExclusiveLayerFiles(orphans, surviving []ScopeState) map[string][]string {
	claimed := make(map[string]struct{})
	for _, s := range surviving {
		for _, f := range s.FileList {
			claimed[f] = struct{}{}
		}
	}
	ordered := append([]ScopeState(nil), orphans...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].ScopeKey < ordered[j].ScopeKey })

	out := make(map[string][]string, len(ordered))
	for _, s := range ordered {
		files := make([]string, 0, len(s.FileList))
		for _, f := range s.FileList {
			if _, taken := claimed[f]; taken {
				continue
			}
			claimed[f] = struct{}{}
			files = append(files, f)
		}
		out[s.ScopeKey] = files
	}
	return out
}

// StampedScope is a stored layer with the time its last analysis was persisted.
type StampedScope struct {
	ScopeState
	UpdatedAt time.Time
}

// LayerRef names a layer by its parts, for reports.
type LayerRef struct {
	Root     string
	Language string
	Mode     ExtractMode
}

func layerRef(scopeKey string) LayerRef {
	root, language, mode, _ := ScopeKeyParts(scopeKey)
	return LayerRef{Root: root, Language: language, Mode: mode}
}

// BlockedLayer is an orphan layer a run keeps for now: surviving layers in
// Reanalyze were analyzed no later than it, so an entity shared with one of
// them by FQN may still point at this layer's files and removal would drop it.
type BlockedLayer struct {
	LayerRef
	ScopeKey  string
	Reanalyze []LayerRef
}

// PlanOrphanPrune splits orphans into the layers that are safe to remove and
// the layers blocked until the stale surviving layers are re-analyzed. A
// survivor counts when it has a root and lists files; legacy and empty layers
// cannot own an entity. Rationale: 12-Scope-Docs/CD-DOMAINMAP-ORPHAN-SCOPE-GC.md.
func PlanOrphanPrune(orphans, survivors []StampedScope) (removable []StampedScope, blocked []BlockedLayer) {
	live := make([]StampedScope, 0, len(survivors))
	for _, s := range survivors {
		if _, _, _, ok := ScopeKeyParts(s.ScopeKey); ok && len(s.FileList) > 0 {
			live = append(live, s)
		}
	}
	ordered := append([]StampedScope(nil), orphans...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].ScopeKey < ordered[j].ScopeKey })

	for _, o := range ordered {
		var stale []string
		for _, s := range live {
			if !s.UpdatedAt.After(o.UpdatedAt) {
				stale = append(stale, s.ScopeKey)
			}
		}
		if len(stale) == 0 {
			removable = append(removable, o)
			continue
		}
		sort.Strings(stale)
		refs := make([]LayerRef, 0, len(stale))
		for _, k := range stale {
			refs = append(refs, layerRef(k))
		}
		blocked = append(blocked, BlockedLayer{LayerRef: layerRef(o.ScopeKey), ScopeKey: o.ScopeKey, Reanalyze: refs})
	}
	return removable, blocked
}

// PrunedLayer is one orphan layer a prune run removed, or would remove.
type PrunedLayer struct {
	ScopeKey  string
	Root      string
	Language  string
	Mode      ExtractMode
	Files     int
	Entities  int
	Relations int
}

// NewPrunedLayer builds the empty report entry of scopeKey.
func NewPrunedLayer(scopeKey string) PrunedLayer {
	root, language, mode, _ := ScopeKeyParts(scopeKey)
	return PrunedLayer{ScopeKey: scopeKey, Root: root, Language: language, Mode: mode}
}

// OrphanPruneReport is the outcome of one prune run. Layers are the ones
// removed (or that would be); Blocked are the ones kept for now. Vectors is
// set when an apply also purged ghost vectors.
type OrphanPruneReport struct {
	WorkspaceID string
	Applied     bool
	Layers      []PrunedLayer
	Blocked     []BlockedLayer
	Files       int
	Entities    int
	Relations   int
	Vectors     *VectorPurgeReport
}

// Finalize sorts Layers and Blocked by key and recomputes the totals.
func (r *OrphanPruneReport) Finalize() {
	sort.Slice(r.Layers, func(i, j int) bool { return r.Layers[i].ScopeKey < r.Layers[j].ScopeKey })
	sort.Slice(r.Blocked, func(i, j int) bool { return r.Blocked[i].ScopeKey < r.Blocked[j].ScopeKey })
	r.Files, r.Entities, r.Relations = 0, 0, 0
	for _, l := range r.Layers {
		r.Files += l.Files
		r.Entities += l.Entities
		r.Relations += l.Relations
	}
}

// OrphanScopePruner removes the given orphan layers in one transaction.
// apply=false runs the same statements and rolls them back (preview).
type OrphanScopePruner interface {
	PruneOrphanScopes(ctx context.Context, workspaceID string, orphanKeys []string, apply bool) (OrphanPruneReport, error)
}
