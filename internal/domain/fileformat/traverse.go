package fileformat

import (
	"fmt"
	"strconv"
	"strings"
)

// nestedGet traverses a dot-separated path in an arbitrary map/slice tree.
// Numeric segments address slice indices (e.g. "servers.0.host").
// Returns (value, true) on success; (nil, false) when path is absent.
func nestedGet(doc map[string]any, path string) (any, bool) {
	parts := strings.SplitN(path, ".", 2)
	v, ok := doc[parts[0]]
	if !ok {
		return nil, false
	}
	if len(parts) == 1 {
		return v, true
	}
	return nestedGetAny(v, parts[1])
}

func nestedGetAny(node any, path string) (any, bool) {
	parts := strings.SplitN(path, ".", 2)
	seg := parts[0]
	rest := ""
	if len(parts) == 2 {
		rest = parts[1]
	}

	switch n := node.(type) {
	case map[string]any:
		child, ok := n[seg]
		if !ok {
			return nil, false
		}
		if rest == "" {
			return child, true
		}
		return nestedGetAny(child, rest)
	case []any:
		idx, err := strconv.Atoi(seg)
		if err != nil || idx < 0 || idx >= len(n) {
			return nil, false
		}
		if rest == "" {
			return n[idx], true
		}
		return nestedGetAny(n[idx], rest)
	}
	return nil, false
}

// nestedSet mutates doc in place, setting path to value.
// Creates intermediate maps as needed. Returns an error if a non-terminal
// segment resolves to a scalar (cannot descend further).
func nestedSet(doc map[string]any, path, value string) error {
	parts := strings.SplitN(path, ".", 2)
	seg := parts[0]

	if len(parts) == 1 {
		doc[seg] = value
		return nil
	}

	rest := parts[1]
	child, exists := doc[seg]
	if !exists {
		child = map[string]any{}
		doc[seg] = child
	}

	switch c := child.(type) {
	case map[string]any:
		return nestedSet(c, rest, value)
	case []any:
		return nestedSetSlice(c, doc, seg, rest, value)
	default:
		return fmt.Errorf("cannot descend into %T at segment %q", child, seg)
	}
}

func nestedSetSlice(arr []any, parent map[string]any, key, rest, value string) error {
	firstSeg := strings.SplitN(rest, ".", 2)[0]
	idx, err := strconv.Atoi(firstSeg)
	if err != nil || idx < 0 || idx >= len(arr) {
		return fmt.Errorf("array index %q out of range (len=%d)", firstSeg, len(arr))
	}

	afterIdx := ""
	if i := strings.Index(rest, "."); i >= 0 {
		afterIdx = rest[i+1:]
	}

	if afterIdx == "" {
		arr[idx] = value
		parent[key] = arr
		return nil
	}

	sub, ok := arr[idx].(map[string]any)
	if !ok {
		return fmt.Errorf("cannot descend into %T at index %d", arr[idx], idx)
	}
	if err := nestedSet(sub, afterIdx, value); err != nil {
		return err
	}
	arr[idx] = sub
	parent[key] = arr
	return nil
}
