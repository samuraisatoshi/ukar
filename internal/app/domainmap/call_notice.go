package dmapp

// call_notice.go — the notice that keeps an empty who-calls answer from reading as "nobody calls it"
// (CD-DOMAINMAP-CROSS-FILE-CALL-CONFORMANCE; vault 12-Scope-Docs/CD-DOMAINMAP-CROSS-FILE-CALL-CONFORMANCE.md).

import (
	"context"
	"sort"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

const callNoticeTail = "An empty answer here does not prove that nothing calls the entity."

// CallResolutionNotice names the languages, among the ones given, whose extractor does not resolve
// calls into other files, with the kinds that fail. It returns "" when every language is fully
// resolved, or not measured: no notice is better than a guess.
func CallResolutionNotice(languages []string) string {
	seen := map[string]bool{}
	var parts []string
	for _, raw := range languages {
		l := domainmap.NormalizeCallLanguage(raw)
		if l == "" || seen[l] {
			continue
		}
		seen[l] = true
		if part := callGapText(l); part != "" {
			parts = append(parts, part)
		}
	}
	if len(parts) == 0 {
		return ""
	}
	sort.Strings(parts)
	return "Cross-file call resolution is incomplete for: " + strings.Join(parts, "; ") + ". " + callNoticeTail
}

// callGapText describes one language, or returns "" when it has nothing to report.
func callGapText(l string) string {
	syntax, ok := domainmap.CallCapabilityFor(l, domainmap.ExtractModeSyntax)
	if !ok || len(syntax.Gaps()) == 0 {
		return ""
	}
	if typed, _ := domainmap.CallCapabilityFor(l, domainmap.ExtractModeTypeCheck); len(typed.Gaps()) == 0 {
		return l + " (call edges only after an analysis in type_check mode)"
	}
	if syntax.NoCallEdges {
		return l + " (no call edges)"
	}
	kinds := make([]string, 0, 2)
	for _, k := range syntax.Gaps() {
		kinds = append(kinds, string(k))
	}
	return l + " (" + strings.Join(kinds, ", ") + ")"
}

// CallResolutionNotice builds the notice for the languages of the roots registered for a
// workspace. It never fails an answer: an unreadable registry gives no notice.
func (s *DomainRootService) CallResolutionNotice(ctx context.Context, workspaceID string) string {
	roots, err := s.repo.List(ctx, workspaceID)
	if err != nil {
		return ""
	}
	languages := make([]string, 0, len(roots))
	for _, r := range roots {
		languages = append(languages, r.Language)
	}
	return CallResolutionNotice(languages)
}
