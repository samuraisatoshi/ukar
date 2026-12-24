package envsnap

import "sort"

// MergeStrategy controls conflict resolution behaviour during envset-merge.
type MergeStrategy string

const (
	// MergeStrategyOverwrite: source wins on every key; target keys absent in source are preserved.
	MergeStrategyOverwrite MergeStrategy = "overwrite"
	// MergeStrategyAdditive: source adds keys absent in target; existing target keys are untouched.
	MergeStrategyAdditive MergeStrategy = "additive"
	// MergeStrategySelective: conflicts require an explicit entry in the resolutions map.
	// Unresolved conflicts → ErrUnresolvedConflict.
	MergeStrategySelective MergeStrategy = "selective"
	// MergeStrategyDeep is an input alias of selective (CD-339): accepted on the
	// wire and normalised to selective per-key conflict-resolution semantics.
	MergeStrategyDeep MergeStrategy = "deep"
)

// Valid reports whether s is a recognised strategy (deep is a selective alias).
func (s MergeStrategy) Valid() bool {
	return s == MergeStrategyOverwrite || s == MergeStrategyAdditive ||
		s == MergeStrategySelective || s == MergeStrategyDeep
}

// canonical collapses input aliases to their semantic strategy. "deep" is an
// alias of "selective" (CD-339) — both perform per-key conflict resolution.
func (s MergeStrategy) canonical() MergeStrategy {
	if s == MergeStrategyDeep {
		return MergeStrategySelective
	}
	return s
}

// MergeEntries produces a merged entry set from base and source using strategy.
//
// Parameters:
//   - base:        entries from the target environment's latest snapshot
//   - source:      entries from the source snapshot being merged in
//   - strategy:    overwrite | additive | selective
//   - resolutions: required for selective; maps EnvKey → "source" | "base" | literal value
//
// Returns:
//   - merged:  the resulting entry slice (caller constructs new snapshot)
//   - applied: resolutions that were actually used (for audit)
//   - err:     ErrInvalidMergeStrategy | ErrUnresolvedConflict
//
// Point-in-time copy semantics: no back-reference to source is stored,
// making merge chains and cycles structurally impossible.
func MergeEntries(
	base []EnvEntry,
	source []EnvEntry,
	strategy MergeStrategy,
	resolutions map[EnvKey]string,
) (merged []EnvEntry, applied map[EnvKey]string, err error) {
	if !strategy.Valid() {
		return nil, nil, ErrInvalidMergeStrategy
	}

	baseMap := entriesToMap(base)
	sourceMap := entriesToMap(source)
	result := make(map[EnvKey]string, len(baseMap)+len(sourceMap))
	applied = make(map[EnvKey]string)

	// Seed result with all base keys
	for k, v := range baseMap {
		result[k] = v
	}

	var unresolvedKeys []EnvKey

	for k, sv := range sourceMap {
		bv, inBase := baseMap[k]
		switch strategy.canonical() {
		case MergeStrategyOverwrite:
			result[k] = sv

		case MergeStrategyAdditive:
			if !inBase {
				result[k] = sv
			}

		case MergeStrategySelective:
			if !inBase || sv == bv {
				result[k] = sv // no conflict
			} else {
				res, hasRes := resolutions[k]
				if !hasRes {
					unresolvedKeys = append(unresolvedKeys, k)
					continue
				}
				switch res {
				case "source":
					result[k] = sv
					applied[k] = "source"
				case "base":
					result[k] = bv
					applied[k] = "base"
				default:
					result[k] = res // literal value override
					applied[k] = res
				}
			}
		}
	}

	if len(unresolvedKeys) > 0 {
		return nil, nil, ErrUnresolvedConflict{Keys: unresolvedKeys}
	}

	return mapToEntries(result), applied, nil
}

func entriesToMap(entries []EnvEntry) map[EnvKey]string {
	m := make(map[EnvKey]string, len(entries))
	for _, e := range entries {
		m[e.Key()] = e.Value()
	}
	return m
}

// mapToEntries converts a result map back to a sorted, non-sensitive entry slice.
// Sensitivity is re-classified so callers get correct IsSensitiveKey behaviour.
func mapToEntries(m map[EnvKey]string) []EnvEntry {
	keys := make([]EnvKey, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })

	entries := make([]EnvEntry, 0, len(keys))
	for _, k := range keys {
		e, _ := NewEnvEntry(k, m[k], IsSensitiveKey(string(k)))
		entries = append(entries, e)
	}
	return entries
}
