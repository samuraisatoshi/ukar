package domainmap

import "context"

// One plan for the prune and for the index: what an orphan layer may lose is decided here
// only. Rules: 12-Scope-Docs/CD-DOMAINMAP-ORPHAN-SCOPE-GC.md and, for the index,
// 12-Scope-Docs/CD-RAGINDEX-ROOT-SCOPED-PRUNE.md (Decision 1).

// OrphanRemovalPlan is the outcome of planning the removal of some orphan layers.
type OrphanRemovalPlan struct {
	// Removable are the orphan layers every surviving layer is newer than.
	Removable []StampedScope
	// Blocked are the orphan layers a stale surviving layer keeps alive.
	Blocked []BlockedLayer
	// Exclusive maps each removable layer's key to the files only orphan layers list that
	// the run removes. A file a surviving or blocked layer lists is never in it; a file
	// several removable layers list belongs to the first in key order.
	Exclusive map[string][]string
}

// PlanOrphanRemoval plans the removal of the layers named by orphanKeys out of states,
// the stored layers of one workspace. A key with no stored layer is ignored.
func PlanOrphanRemoval(states []StampedScope, orphanKeys []string) OrphanRemovalPlan {
	wanted := make(map[string]struct{}, len(orphanKeys))
	for _, k := range orphanKeys {
		wanted[k] = struct{}{}
	}
	var orphans, surviving []StampedScope
	for _, s := range states {
		if _, ok := wanted[s.ScopeKey]; ok {
			orphans = append(orphans, s)
		} else {
			surviving = append(surviving, s)
		}
	}

	removable, blocked := PlanOrphanPrune(orphans, surviving)

	blockedKeys := make(map[string]struct{}, len(blocked))
	for _, b := range blocked {
		blockedKeys[b.ScopeKey] = struct{}{}
	}
	kept := make([]ScopeState, 0, len(surviving)+len(blocked))
	for _, s := range surviving {
		kept = append(kept, s.ScopeState)
	}
	for _, o := range orphans {
		if _, isBlocked := blockedKeys[o.ScopeKey]; isBlocked {
			kept = append(kept, o.ScopeState)
		}
	}
	removableStates := make([]ScopeState, 0, len(removable))
	for _, s := range removable {
		removableStates = append(removableStates, s.ScopeState)
	}
	return OrphanRemovalPlan{Removable: removable, Blocked: blocked, Exclusive: ExclusiveLayerFiles(removableStates, kept)}
}

// Files is the set of files the plan removes, across all removable layers.
func (p OrphanRemovalPlan) Files() map[string]struct{} {
	out := make(map[string]struct{})
	for _, files := range p.Exclusive {
		for _, f := range files {
			out[f] = struct{}{}
		}
	}
	return out
}

// ScopeStampReader lists the stored layers of a workspace with the time of their last
// analysis. It reads without locking: it only informs a decision, it never removes.
type ScopeStampReader interface {
	ListStamped(ctx context.Context, workspaceID string) ([]StampedScope, error)
}

// OrphanFileSource tells which files of a workspace only removable orphan layers own,
// that is, the files whose entities the index may skip.
type OrphanFileSource interface {
	RemovableOrphanFiles(ctx context.Context, workspaceID string) (map[string]struct{}, error)
}
