package mcppolicy

// IsErrorLike reports whether a 2xx JSON object signals an error or block.
func IsErrorLike(value any) bool {
	m, ok := value.(map[string]any)
	if !ok || m == nil {
		return false
	}
	if s, ok := m["error"].(string); ok && s != "" {
		return true
	}
	if b, ok := m["ok"].(bool); ok && !b {
		return true
	}
	if b, ok := m["success"].(bool); ok && !b {
		return true
	}
	if b, ok := m["blocked"].(bool); ok && b {
		return true
	}
	for _, k := range []string{"errors", "violations"} {
		if arr, ok := m[k].([]any); ok && len(arr) > 0 {
			return true
		}
	}
	return false
}
