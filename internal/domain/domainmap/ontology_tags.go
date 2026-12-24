package domainmap

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// OntologyTagKind classifies an explicit ontological annotation inside source comments.
type OntologyTagKind string

const (
	TagRule       OntologyTagKind = "rule"
	TagInvariant  OntologyTagKind = "invariant"
	TagDecision   OntologyTagKind = "decision"
	TagCapability OntologyTagKind = "capability"
)

// OntologyTag links a source comment annotation to its innermost enclosing CodeEntity.
type OntologyTag struct {
	Kind      OntologyTagKind `json:"kind"`
	ID        string          `json:"id"`
	EntityFQN string          `json:"entity_fqn"`
	File      string          `json:"file"`
	Line      int             `json:"line"`
	Evidence  string          `json:"evidence"`
	Note      string          `json:"note,omitempty"`
}

// OntologyTagScanner extracts explicit @rule, @invariant, @decision, and @capability tags
// across source files inside an analyzed scope root.
type OntologyTagScanner interface {
	ScanScope(ctx context.Context, root string, entities []CodeEntity) ([]OntologyTag, error)
}

var ontologyTagRE = regexp.MustCompile(`@(rule|invariant|decision|capability)\s+([A-Za-z][A-Za-z0-9._:/-]{1,80})(?:\s+(.*))?$`)

// ScanOntologyTags scans source lines of file for @rule, @invariant, @decision, and @capability
// comment annotations and binds each tag to the best-matching CodeEntity span.
func ScanOntologyTags(file string, src []byte, entities []CodeEntity) []OntologyTag {
	if len(src) == 0 || len(entities) == 0 {
		return nil
	}
	var fileEnts []CodeEntity
	for _, e := range entities {
		if e.File == file {
			fileEnts = append(fileEnts, e)
		}
	}
	if len(fileEnts) == 0 {
		return nil
	}

	lines := strings.Split(string(src), "\n")
	seen := make(map[string]struct{})
	var out []OntologyTag
	for i, rawLine := range lines {
		commentText, ok := extractCommentSegment(rawLine)
		if !ok {
			continue
		}
		m := ontologyTagRE.FindStringSubmatch(commentText)
		if len(m) < 3 {
			continue
		}
		lineNum := i + 1
		owner, bound := bindTagToEntity(lines, lineNum, fileEnts)
		if !bound {
			continue
		}
		kind := OntologyTagKind(m[1])
		id := strings.TrimSpace(m[2])
		note := ""
		if len(m) > 3 {
			note = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(m[3]), "*/"))
		}
		key := fmt.Sprintf("%s|%s|%s|%d", owner.FQN, kind, id, lineNum)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, OntologyTag{
			Kind:      kind,
			ID:        id,
			EntityFQN: owner.FQN,
			File:      file,
			Line:      lineNum,
			Evidence:  fmt.Sprintf("%s:%d", file, lineNum),
			Note:      note,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].File != out[j].File {
			return out[i].File < out[j].File
		}
		if out[i].Line != out[j].Line {
			return out[i].Line < out[j].Line
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func extractCommentSegment(line string) (string, bool) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return "", false
	}
	for _, prefix := range []string{"///", "//!", "//", "#", "/*", "*", "--", `"""`, `'''`} {
		if strings.HasPrefix(trimmed, prefix) {
			return trimmed, true
		}
	}
	if idx := strings.Index(line, "//"); idx >= 0 {
		return line[idx:], true
	}
	if idx := strings.Index(line, "/*"); idx >= 0 {
		return line[idx:], true
	}
	if idx := strings.Index(line, "#"); idx >= 0 {
		// Avoid C preprocessor directives like #define unless they carry an ontology tag in a comment.
		rest := line[idx:]
		if ontologyTagRE.MatchString(rest) {
			return rest, true
		}
	}
	return "", false
}

func bindTagToEntity(lines []string, tagLine int, fileEnts []CodeEntity) (CodeEntity, bool) {
	// 1. Narrowest enclosing non-package span.
	var spannedNonPkg []CodeEntity
	for _, e := range fileEnts {
		if e.Kind != EntityKindPackage && e.EndLine > 0 && e.EndLine >= e.Line {
			spannedNonPkg = append(spannedNonPkg, e)
		}
	}
	enclosing, hasEnclosing := innermostPreferNonPkg(spannedNonPkg, tagLine)
	if hasEnclosing && enclosing.Kind != EntityKindStruct && enclosing.Kind != EntityKindInterface && enclosing.Kind != EntityKindType {
		return enclosing, true
	}

	// 2. Leading doc-comment binding: nearest entity starting after tagLine separated
	// only by blank lines, comments, or decorators/attributes. If inside a container
	// type (struct/interface/type), prefer a doc-commented child over the container itself.
	var bestDoc CodeEntity
	foundDoc := false
	for _, e := range fileEnts {
		if e.Kind == EntityKindPackage || e.Line <= tagLine {
			continue
		}
		if hasEnclosing && (e.Line < enclosing.Line || e.Line > enclosing.EndLine) {
			continue
		}
		if !gapIsDocOnly(lines, tagLine, e.Line) {
			continue
		}
		if !foundDoc || e.Line < bestDoc.Line || (e.Line == bestDoc.Line && narrowerSpan(e, bestDoc)) {
			bestDoc, foundDoc = e, true
		}
	}
	if foundDoc {
		return bestDoc, true
	}
	if hasEnclosing {
		return enclosing, true
	}

	// 3. Fallback for inline comments or regex extractors with EndLine == 0: nearest preceding non-package entity.
	var bestPrev CodeEntity
	foundPrev := false
	for _, e := range fileEnts {
		if e.Kind == EntityKindPackage || e.Line <= 0 || e.Line > tagLine {
			continue
		}
		if !foundPrev || e.Line > bestPrev.Line || (e.Line == bestPrev.Line && e.FQN < bestPrev.FQN) {
			bestPrev, foundPrev = e, true
		}
	}
	if foundPrev {
		return bestPrev, true
	}
	for _, e := range fileEnts {
		if e.Kind == EntityKindPackage {
			return e, true
		}
	}
	return CodeEntity{}, false
}

func innermostPreferNonPkg(spanned []CodeEntity, line int) (CodeEntity, bool) {
	var best CodeEntity
	found := false
	for _, e := range spanned {
		if line < e.Line || line > e.EndLine {
			continue
		}
		if !found || narrowerSpan(e, best) {
			best, found = e, true
		}
	}
	return best, found
}

func narrowerSpan(a, b CodeEntity) bool {
	if (a.Kind == EntityKindPackage) != (b.Kind == EntityKindPackage) {
		return b.Kind == EntityKindPackage
	}
	return narrower(a, b)
}

func gapIsDocOnly(lines []string, tagLine, entityLine int) bool {
	for ln := tagLine + 1; ln < entityLine; ln++ {
		if ln-1 < 0 || ln-1 >= len(lines) {
			return false
		}
		t := strings.TrimSpace(lines[ln-1])
		if t == "" {
			continue
		}
		if strings.HasPrefix(t, "//") || strings.HasPrefix(t, "#") ||
			strings.HasPrefix(t, "/*") || strings.HasPrefix(t, "*") ||
			strings.HasPrefix(t, "*/") || strings.HasPrefix(t, "@") ||
			strings.HasPrefix(t, "[") {
			continue
		}
		return false
	}
	return true
}
