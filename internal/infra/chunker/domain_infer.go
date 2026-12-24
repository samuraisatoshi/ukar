// Package chunker — domain_infer.go
// Domain inference from file path segments.
package chunker

import "strings"

// InferBoundedContext extracts a bounded-context label from a file path by
// scanning its segments for well-known DDD layer identifiers.
//
// Segment priority (first match wins):
//  1. internal/domain/<name>     → <name>
//  2. contains "domain/"          → domain
//  3. contains "application/"     → application
//  4. contains "infrastructure/"  → infrastructure
//  5. contains "infra/"           → infrastructure
//  6. contains "app/"             → application
//  7. fallback                    → empty string
func InferBoundedContext(path string) string {
	// Normalise separators.
	p := strings.ReplaceAll(path, "\\", "/")
	parts := strings.Split(p, "/")

	for i, seg := range parts {
		if seg == "domain" && i+1 < len(parts) {
			next := parts[i+1]
			if next != "" && !strings.Contains(next, ".") {
				return next
			}
			return "domain"
		}
	}

	lower := strings.ToLower(p)
	switch {
	case strings.Contains(lower, "/domain/"):
		return "domain"
	case strings.Contains(lower, "/application/"):
		return "application"
	case strings.Contains(lower, "/infrastructure/"):
		return "infrastructure"
	case strings.Contains(lower, "/infra/"):
		return "infrastructure"
	case strings.Contains(lower, "/app/"):
		return "application"
	}
	return ""
}
