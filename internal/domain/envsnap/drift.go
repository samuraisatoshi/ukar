package envsnap

import (
	"sort"

	"github.com/samuraisatoshi/ukar/internal/domain/shared"
)

// DriftKind classifies the nature of a single env var change vs baseline.
type DriftKind string

const (
	DriftKindAdded   DriftKind = "added"
	DriftKindRemoved DriftKind = "removed"
	DriftKindChanged DriftKind = "changed"
)

// DriftEntry describes one key that differs between baseline and current snapshot.
type DriftEntry struct {
	Key           EnvKey
	BaselineValue string // "***" if IsSensitiveKey(Key); empty for Added
	CurrentValue  string // "***" if IsSensitiveKey(Key); empty for Removed
	Kind          DriftKind
}

// DriftReport is the result of DetectDrift.
type DriftReport struct {
	BaselineHash SnapshotHash
	CurrentHash  SnapshotHash
	Added        []DriftEntry
	Removed      []DriftEntry
	Changed      []DriftEntry
}

// HasDrift returns true when any entries differ.
func (d DriftReport) HasDrift() bool {
	return len(d.Added)+len(d.Removed)+len(d.Changed) > 0
}

// DetectDrift computes the symmetric difference between baseline and current entry sets.
// It short-circuits immediately when hashes match, avoiding any per-key walk.
// All returned values are masked via IsSensitiveKey before returning.
// The result slices are sorted by Key (deterministic output).
func DetectDrift(baselineHash, currentHash SnapshotHash, baseline, current []EnvEntry) DriftReport {
	report := DriftReport{BaselineHash: baselineHash, CurrentHash: currentHash}

	// Short-circuit: identical content → clean
	if baselineHash == currentHash {
		return report
	}

	baseMap := entriesToMap(baseline)
	currMap := entriesToMap(current)
	seen := make(map[EnvKey]bool, len(baseMap))

	// Phase 1: walk baseline → find Removed and Changed
	for k, bv := range baseMap {
		seen[k] = true
		cv, inCurrent := currMap[k]
		if !inCurrent {
			report.Removed = append(report.Removed, DriftEntry{
				Key:           k,
				BaselineValue: maskedVal(k, bv),
				Kind:          DriftKindRemoved,
			})
		} else if cv != bv {
			report.Changed = append(report.Changed, DriftEntry{
				Key:           k,
				BaselineValue: maskedVal(k, bv),
				CurrentValue:  maskedVal(k, cv),
				Kind:          DriftKindChanged,
			})
		}
	}

	// Phase 2: walk current → find Added (keys not seen in baseline)
	for k, cv := range currMap {
		if !seen[k] {
			report.Added = append(report.Added, DriftEntry{
				Key:          k,
				CurrentValue: maskedVal(k, cv),
				Kind:         DriftKindAdded,
			})
		}
	}

	// Sort all slices by Key for deterministic output
	sortDrift(report.Added)
	sortDrift(report.Removed)
	sortDrift(report.Changed)

	return report
}

func maskedVal(k EnvKey, v string) string {
	return shared.SecretRef{Sensitive: IsSensitiveKey(string(k))}.Masked(v)
}

func sortDrift(entries []DriftEntry) {
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].Key < entries[j].Key
	})
}
