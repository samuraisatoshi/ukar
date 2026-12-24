package mcppolicy

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
)

type nodeRef struct {
	mapHolder map[string]any
	mapKey    string
	arrHolder []any
	arrIdx    int
	isArray   bool
	size      int
}

func (n nodeRef) get() any {
	if n.isArray {
		return n.arrHolder[n.arrIdx]
	}
	return n.mapHolder[n.mapKey]
}

func (n nodeRef) set(v any) {
	if n.isArray {
		n.arrHolder[n.arrIdx] = v
		return
	}
	n.mapHolder[n.mapKey] = v
}

func heaviest(root map[string]any) *nodeRef {
	var best *nodeRef
	consider := func(cand nodeRef) {
		if best == nil || cand.size > best.size {
			c := cand
			best = &c
		}
	}
	var sizeOf func(cand nodeRef, v any, depth int) int
	sizeOf = func(cand nodeRef, v any, depth int) int {
		if s, ok := v.(string); ok {
			sz := utf16Len(Serialize(s))
			if utf16Len(s) > 40 {
				cand.size = sz
				consider(cand)
			}
			return sz
		}
		if depth > maxWalkDepth || v == nil {
			return utf16Len(Serialize(v))
		}
		switch t := v.(type) {
		case []any:
			sz := 2
			if len(t) > 1 {
				sz += len(t) - 1
			}
			for i, item := range t {
				sz += sizeOf(nodeRef{arrHolder: t, arrIdx: i, isArray: true}, item, depth+1)
			}
			if len(t) > 1 {
				cand.size = sz
				consider(cand)
			}
			return sz
		case map[string]any:
			sz := 2
			if len(t) > 1 {
				sz += len(t) - 1
			}
			for k, child := range t {
				sz += utf16Len(Serialize(k)) + 1 + sizeOf(nodeRef{mapHolder: t, mapKey: k}, child, depth+1)
			}
			return sz
		default:
			return utf16Len(Serialize(v))
		}
	}
	for k, v := range root {
		if !markKeys[k] {
			sizeOf(nodeRef{mapHolder: root, mapKey: k}, v, 0)
		}
	}
	return best
}

func sliceMapArray(holder map[string]any, key string, arr []any, keep int) {
	holder[key] = arr[:keep]
	totalKey := key + "_total"
	if _, ok := toInt(holder[totalKey]); !ok {
		holder[totalKey] = len(arr)
	}
	holder[key+"_shown"] = keep
}

func shrink(n *nodeRef, ratio float64) bool {
	v := n.get()
	if arr, ok := v.([]any); ok {
		keep := int(math.Floor(float64(len(arr)) * ratio))
		if keep < 1 {
			keep = 1
		}
		if keep > len(arr)-1 {
			keep = len(arr) - 1
		}
		if !n.isArray {
			sliceMapArray(n.mapHolder, n.mapKey, arr, keep)
		} else {
			n.set(arr[:keep])
		}
		return true
	}
	s, ok := v.(string)
	if !ok {
		return false
	}
	lines := strings.Split(s, "\n")
	if len(lines) > 2 {
		keep := int(math.Floor(float64(len(lines)) * ratio))
		if keep < 1 {
			keep = 1
		}
		if keep > len(lines)-2 {
			keep = len(lines) - 2
		}
		n.set(cutLines(s, keep))
		return true
	}
	runes := []rune(s)
	keep := int(math.Floor(float64(len(runes))*ratio)) - 16
	if keep < 8 {
		keep = 8
	}
	if keep > len(runes)-16 {
		keep = len(runes) - 16
	}
	if keep >= len(runes)-8 || keep < 0 {
		return false
	}
	n.set(string(runes[:keep]) + "…[cut]")
	return true
}

func mark(root map[string]any, total int, ref string, howFn func(map[string]any) string) map[string]any {
	root["truncated"] = true
	root["total"] = total
	root["ref"] = ref
	root["how"] = howFn(root)
	return root
}

func cutToChars(s string, maxChars int) string {
	runes := []rune(s)
	if len(runes) <= maxChars {
		return s
	}
	lines := strings.Split(s, "\n")
	keep := 0
	used := 0
	for keep < len(lines) && used+len([]rune(lines[keep])) < maxChars {
		used += len([]rune(lines[keep])) + 1
		keep++
	}
	if keep > 0 {
		return cutLines(s, keep)
	}
	return string(runes[:maxChars]) + "…[cut]"
}

func coarse(v any, maxChars, maxRows, depth int) any {
	if s, ok := v.(string); ok {
		return cutToChars(s, maxChars)
	}
	if depth > maxWalkDepth || v == nil {
		return v
	}
	if arr, ok := v.([]any); ok {
		limit := maxRows
		if len(arr) < limit {
			limit = len(arr)
		}
		out := make([]any, limit)
		for i := 0; i < limit; i++ {
			out[i] = coarse(arr[i], maxChars, maxRows, depth+1)
		}
		return out
	}
	m, ok := v.(map[string]any)
	if !ok {
		return v
	}
	out := make(map[string]any, len(m))
	for k, child := range m {
		out[k] = coarse(child, maxChars, maxRows, depth+1)
	}
	for k, child := range m {
		arr, isArr := child.([]any)
		if !isArr || len(arr) <= maxRows {
			continue
		}
		if prev, ok := toInt(m[k+"_total"]); ok {
			out[k+"_total"] = prev
		} else {
			out[k+"_total"] = len(arr)
		}
		out[k+"_shown"] = maxRows
	}
	return out
}

func fitResult(work any, capTokens, total int, ref string, howFn func(map[string]any) string, original string) map[string]any {
	root := mark(wrapRoot(work), total, ref, howFn)
	if TokensOf(root) > capTokens*4 {
		maxRows := capTokens / 8
		if maxRows < 1 {
			maxRows = 1
		}
		root = mark(coarse(root, capTokens*4, maxRows, 0).(map[string]any), total, ref, howFn)
		root["ref"] = ref
	}
	for i := 0; i < maxShrinkSteps; i++ {
		root["how"] = howFn(root)
		t := TokensOf(root)
		if t <= capTokens {
			return root
		}
		node := heaviest(root)
		if node == nil || !shrink(node, float64(capTokens)/float64(t)) {
			break
		}
	}
	root["how"] = howFn(root)
	if TokensOf(root) <= capTokens {
		return root
	}
	return Envelope(original, capTokens, total, ref)
}

// Envelope returns a character preview wrapped with ref metadata within capTokens.
func Envelope(original string, capTokens, total int, ref string) map[string]any {
	out := map[string]any{
		"preview":   "",
		"truncated": true,
		"total":     total,
		"ref":       ref,
		"how":       RefHow,
	}
	runes := []rune(original)
	keep := capTokens*4 - utf16Len(Serialize(out)) - 8
	if keep < 0 {
		keep = 0
	}
	if keep > len(runes) {
		keep = len(runes)
	}
	out["preview"] = string(runes[:keep]) + "…"
	for keep > 0 && TokensOf(out) > capTokens {
		keep = int(math.Floor(float64(keep) * 0.8))
		out["preview"] = string(runes[:keep]) + "…"
	}
	if TokensOf(out) > capTokens {
		delete(out, "preview")
	}
	if TokensOf(out) > capTokens {
		return map[string]any{"truncated": true, "ref": ref, "how": RefHow}
	}
	return out
}

// CapErrorText caps an error message at capTokens with a ref pointer tail.
func CapErrorText(text, ref string, capTokens int) (string, bool) {
	if capTokens <= 0 {
		capTokens = ErrorTokens
	}
	tail := fmt.Sprintf(" …[error cut; %s: %s]", RefHow, ref)
	fits := func(t string) bool {
		return TokensOf([]any{map[string]any{"type": "text", "text": t}}) <= capTokens
	}
	if fits(text) {
		return text, false
	}
	runes := []rune(text)
	keep := capTokens*4 - 40 - utf16Len(tail)
	if keep > len(runes) {
		keep = len(runes)
	}
	for keep > 0 && !fits(string(runes[:keep])+tail) {
		keep = int(math.Floor(float64(keep) * 0.9))
	}
	if keep < 0 {
		keep = 0
	}
	return string(runes[:keep]) + tail, true
}

// ErrorTooLong reports whether error text exceeds ErrorTokens.
func ErrorTooLong(text string) bool {
	return TokensOf([]any{map[string]any{"type": "text", "text": text}}) > ErrorTokens
}

func deepClone(v any) any {
	raw, err := json.Marshal(v)
	if err != nil {
		return v
	}
	var out any
	if err := json.Unmarshal(raw, &out); err != nil {
		return v
	}
	return out
}

func toInt(v any) (int, bool) {
	switch t := v.(type) {
	case int:
		return t, true
	case int64:
		return int(t), true
	case float64:
		return int(t), true
	default:
		return 0, false
	}
}
