package guard

import (
	"strings"

	ds "github.com/samuraisatoshi/ukar/internal/domain/docsummary"
	"github.com/samuraisatoshi/ukar/internal/domain/filemanager"
)

// refFilePrefix starts a file ref. A ref may end with a line range, for example #L1-3.
const refFilePrefix = "ref:file:"

// SensitiveMatcher is the SensitiveMatcher adapter. It wraps the sensitive file rules of the file manager.
type SensitiveMatcher struct{}

var _ ds.SensitiveMatcher = (*SensitiveMatcher)(nil)

// NewSensitiveMatcher builds the matcher. It has no state.
func NewSensitiveMatcher() *SensitiveMatcher { return &SensitiveMatcher{} }

// Match checks the raw target, the target without the ref prefix, and the target without the line range.
// A match on any form is a match. The rule is the label of the first form that matches. An empty path is not sensitive.
func (m *SensitiveMatcher) Match(path string) (string, bool) {
	for _, form := range targetForms(path) {
		if rule, blocked := filemanager.SensitiveRule(form); blocked {
			return rule, true
		}
	}
	return "", false
}

// targetForms lists the path forms to check. The raw form comes first, so that a real file name
// such as secrets#.env is caught. The cleaned forms catch app/prod.env#L1-3.
func targetForms(path string) []string {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return nil
	}
	forms := []string{trimmed}
	if len(trimmed) >= len(refFilePrefix) && strings.EqualFold(trimmed[:len(refFilePrefix)], refFilePrefix) {
		trimmed = trimmed[len(refFilePrefix):]
		forms = append(forms, trimmed)
	}
	if i := strings.IndexByte(trimmed, '#'); i >= 0 {
		forms = append(forms, trimmed[:i])
	}
	return forms
}
