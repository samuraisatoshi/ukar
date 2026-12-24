package mcppolicy

import (
	"fmt"
	"math"
	"strings"
)

// RefHow is the standard continuation hint attached to every cut result.
const RefHow = "call ref_read with this ref for the rest"

// PendingRef is used to test whether a result would be cut before storing a ref.
const PendingRef = "ref:pending:00000000000000000000000000000000"

const (
	maxReadLines   = 400
	tokensPerLine  = 15
	maxShrinkSteps = 120
	maxWalkDepth   = 16
)

var markKeys = map[string]bool{
	"truncated": true,
	"total":     true,
	"ref":       true,
	"how":       true,
}

// CapOptions controls structural capping for one tool result.
type CapOptions struct {
	Class      ToolClass
	Ref        string
	Hot        bool
	Full       bool
	MaxChars   int
	LimitLines int
}

// CapOutcome holds the capped (or unchanged) result and whether a cut occurred.
type CapOutcome struct {
	Value     any
	Truncated bool
}

type primaryLoc struct {
	path []string
	kind string // "rows" or "text"
}

type capLimits struct {
	tokens int
	rows   int
	lines  int
}

func limitsFor(opts CapOptions, value any) capLimits {
	if IsErrorLike(value) {
		return capLimits{tokens: ErrorTokens}
	}
	if opts.Class == ClassMutation {
		return capLimits{tokens: TotalTokens}
	}
	b := ClassBudgets[opts.Class]
	if opts.MaxChars > 0 {
		return capLimits{tokens: int(math.Ceil(float64(opts.MaxChars) / 4.0))}
	}
	if opts.Class == ClassRead && opts.LimitLines > b.Lines {
		lines := opts.LimitLines
		if lines > maxReadLines {
			lines = maxReadLines
		}
		tok := lines * tokensPerLine
		if b.Tokens > tok {
			tok = b.Tokens
		}
		return capLimits{tokens: tok, lines: lines}
	}
	return capLimits{tokens: b.Tokens, rows: b.Rows, lines: b.Lines}
}

// WouldCut reports whether CapResult would cut value using opts.
func WouldCut(value any, opts CapOptions) bool {
	opts.Ref = PendingRef
	return CapResult(value, opts).Truncated
}

// CapResult cuts value to its class budget while preserving structure and ref metadata.
func CapResult(value any, opts CapOptions) CapOutcome {
	if opts.Full || ClassBudgets[opts.Class].Uncapped {
		return CapOutcome{Value: value, Truncated: false}
	}
	limits := limitsFor(opts, value)
	total := TokensOf(value)
	original := Serialize(value)
	work := deepClone(value)
	var primary *primaryLoc
	cut := false
	errorLike := IsErrorLike(value)

	if !errorLike {
		if limits.rows > 0 {
			if next, key, ok := cutPrimaryRows(work, limits.rows); ok {
				work = next
				primary = &primaryLoc{path: []string{key}, kind: "rows"}
				cut = true
			}
		}
		if limits.lines > 0 {
			if next, path, ok := cutLongText(work, limits.lines); ok {
				work = next
				cut = true
				if primary == nil {
					primary = &primaryLoc{path: path, kind: "text"}
				}
			}
		}
	}

	if !cut && total <= limits.tokens {
		return CapOutcome{Value: value, Truncated: false}
	}

	withCursor := opts.Hot && !errorLike
	howFn := func(root map[string]any) string {
		if withCursor && root != nil && primary != nil {
			if n, ok := finalCursor(root, primary); ok {
				return fmt.Sprintf("%s, or cursor=%d", RefHow, n)
			}
		}
		return RefHow
	}

	return CapOutcome{
		Value:     fitResult(work, limits.tokens, total, opts.Ref, howFn, original),
		Truncated: true,
	}
}

func finalCursor(root map[string]any, p *primaryLoc) (int, bool) {
	var node any = root
	for _, k := range p.path {
		m, ok := node.(map[string]any)
		if !ok {
			return 0, false
		}
		node = m[k]
	}
	if p.kind == "rows" {
		arr, ok := node.([]any)
		if !ok {
			return 0, false
		}
		return len(arr), true
	}
	s, ok := node.(string)
	if !ok {
		return 0, false
	}
	lines := strings.Split(s, "\n")
	last := lines[len(lines)-1]
	if strings.HasPrefix(last, "…[cut") {
		return len(lines) - 1, true
	}
	if strings.HasSuffix(last, "…[cut]") {
		if len(lines)-1 < 0 {
			return 0, true
		}
		return len(lines) - 1, true
	}
	return len(lines), true
}

func cutPrimaryRows(work any, rows int) (any, string, bool) {
	if arr, ok := work.([]any); ok {
		if len(arr) <= rows {
			return work, "", false
		}
		return map[string]any{
			"items":       arr[:rows],
			"items_total": len(arr),
			"items_shown": rows,
		}, "items", true
	}
	m, ok := work.(map[string]any)
	if !ok {
		return work, "", false
	}
	bestKey := ""
	bestLen := rows
	for k, v := range m {
		if arr, isArr := v.([]any); isArr && len(arr) > bestLen {
			bestKey = k
			bestLen = len(arr)
		}
	}
	if bestKey == "" {
		return work, "", false
	}
	sliceMapArray(m, bestKey, m[bestKey].([]any), rows)
	return m, bestKey, true
}

func cutLines(s string, keep int) string {
	lines := strings.Split(s, "\n")
	if len(lines) <= keep {
		return s
	}
	return fmt.Sprintf("%s\n…[cut: %d of %d lines]", strings.Join(lines[:keep], "\n"), len(lines)-keep, len(lines))
}

func cutLongText(work any, lines int) (any, []string, bool) {
	if s, ok := work.(string); ok {
		if len(strings.Split(s, "\n")) > lines {
			return map[string]any{"text": cutLines(s, lines)}, []string{"text"}, true
		}
		return work, nil, false
	}
	m, ok := work.(map[string]any)
	if !ok {
		return work, nil, false
	}
	type holderEntry struct {
		obj  map[string]any
		base []string
	}
	holders := []holderEntry{{obj: m}}
	for k, v := range m {
		if sub, isObj := v.(map[string]any); isObj {
			holders = append(holders, holderEntry{obj: sub, base: []string{k}})
		}
	}
	var first []string
	for _, h := range holders {
		for k, v := range h.obj {
			if s, isStr := v.(string); isStr && len(strings.Split(s, "\n")) > lines {
				h.obj[k] = cutLines(s, lines)
				if first == nil {
					p := make([]string, len(h.base)+1)
					copy(p, h.base)
					p[len(h.base)] = k
					first = p
				}
			}
		}
	}
	if first == nil {
		return work, nil, false
	}
	return m, first, true
}

func wrapRoot(work any) map[string]any {
	switch t := work.(type) {
	case map[string]any:
		return t
	case []any:
		return map[string]any{"items": t}
	case string:
		return map[string]any{"text": t}
	default:
		return map[string]any{"value": t}
	}
}
