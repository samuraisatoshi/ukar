package domainmap

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	// RichEntityDocMaxRunes caps the semantic card text so embeddings stay bounded.
	RichEntityDocMaxRunes = 4096
	// RichDocstringMaxRunes caps the docstring excerpt embedded inside a semantic card.
	RichDocstringMaxRunes = 400
)

// RichEntityContext carries code metadata, security roles, ontology links, and
// call-graph neighbors merged into a RichEntityDoc.
type RichEntityContext struct {
	Signature       string
	Docstring       string
	SecurityRoles   []string
	Capabilities    []string
	RuleIDs         []string
	RuleTitles      []string
	InvariantIDs    []string
	ObjectiveTitles []string
	ProblemIDs      []string
	ProblemTitles   []string
	Calls           []string
	CalledBy        []string
}

// RichEntityDoc extends EntityDoc with a full SHA-256 content hash and
// SQL-filterable metadata tags for ontology-aware hybrid retrieval.
type RichEntityDoc struct {
	EntityDoc
	// ContentHash is the full 64-character lowercase SHA-256 hex digest of Content.
	ContentHash string
	// Tags carries deterministic comma-separated filter tags (omitted when empty).
	Tags map[string]string
}

// BuildRichEntityDoc builds a deterministic, rune-bounded semantic card for e.
// Every slice in rctx is deduplicated and sorted bytewise before rendering so
// input permutation never alters Content, ContentHash, Revision, or Tags.
func BuildRichEntityDoc(e CodeEntity, rctx RichEntityContext) RichEntityDoc {
	secRoles := uniqueSorted(rctx.SecurityRoles)
	caps := uniqueSorted(rctx.Capabilities)
	ruleIDs := uniqueSorted(rctx.RuleIDs)
	ruleTitles := uniqueSorted(rctx.RuleTitles)
	invIDs := uniqueSorted(rctx.InvariantIDs)
	objTitles := uniqueSorted(rctx.ObjectiveTitles)
	probIDs := uniqueSorted(rctx.ProblemIDs)
	probTitles := uniqueSorted(rctx.ProblemTitles)
	calls := uniqueSorted(rctx.Calls)
	calledBy := uniqueSorted(rctx.CalledBy)

	head := fmt.Sprintf("%s %s %s (file: %s, line: %d)", e.Kind, e.Name, e.FQN, e.File, e.Line)
	var b strings.Builder
	b.WriteString(head)

	appendBoundedLine(&b, "\nsignature: ", strings.TrimSpace(rctx.Signature), RichDocstringMaxRunes)
	appendBoundedLine(&b, "\ndoc: ", strings.TrimSpace(rctx.Docstring), RichDocstringMaxRunes)
	appendListLine(&b, "\nsecurity_roles: ", secRoles, 256)
	appendListLine(&b, "\ncapabilities: ", caps, 256)
	appendListLine(&b, "\nrules: ", mergeIDsAndTitles(ruleIDs, ruleTitles), 512)
	appendListLine(&b, "\ninvariants: ", invIDs, 256)
	appendListLine(&b, "\nobjectives: ", objTitles, 384)
	appendListLine(&b, "\nproblems: ", mergeIDsAndTitles(probIDs, probTitles), 512)

	used := utf8.RuneCountInString(b.String())
	callsText, calledByText := fitSectionsWithin(RichEntityDocMaxRunes, used, calls, calledBy)
	b.WriteString(callsText)
	b.WriteString(calledByText)

	content := b.String()
	sum := sha256.Sum256([]byte(content))
	fullHash := hex.EncodeToString(sum[:])

	tags := make(map[string]string, 5)
	setTagIfNonEmpty(tags, "capability", caps)
	setTagIfNonEmpty(tags, "rule_ids", ruleIDs)
	setTagIfNonEmpty(tags, "invariant_ids", invIDs)
	setTagIfNonEmpty(tags, "problem_ids", probIDs)
	setTagIfNonEmpty(tags, "security_roles", secRoles)

	return RichEntityDoc{
		EntityDoc: EntityDoc{
			Content:  content,
			Calls:    edgeList(calls, tagListSep, EntityTagMaxChars),
			CalledBy: edgeList(calledBy, tagListSep, EntityTagMaxChars),
			Revision: fullHash[:revisionHexChars],
		},
		ContentHash: fullHash,
		Tags:        tags,
	}
}

func appendBoundedLine(b *strings.Builder, label, value string, maxRunes int) {
	if value == "" {
		return
	}
	trimmed := truncateRunes(value, maxRunes)
	if trimmed == "" {
		return
	}
	b.WriteString(label)
	b.WriteString(trimmed)
}

func appendListLine(b *strings.Builder, label string, items []string, budget int) {
	if len(items) == 0 {
		return
	}
	b.WriteString(label)
	b.WriteString(edgeList(items, docListSep, budget))
}

func setTagIfNonEmpty(tags map[string]string, key string, items []string) {
	if len(items) == 0 {
		return
	}
	tags[key] = edgeList(items, tagListSep, EntityTagMaxChars)
}

func mergeIDsAndTitles(ids, titles []string) []string {
	if len(ids) == 0 {
		return titles
	}
	if len(titles) == 0 {
		return ids
	}
	merged := make([]string, 0, len(ids)+len(titles))
	merged = append(merged, ids...)
	merged = append(merged, titles...)
	return uniqueSorted(merged)
}

func truncateRunes(s string, maxRunes int) string {
	if maxRunes <= 0 || utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	var b strings.Builder
	count := 0
	for _, r := range s {
		if count >= maxRunes {
			break
		}
		b.WriteRune(r)
		count++
	}
	return strings.TrimSpace(b.String())
}

func fitSectionsWithin(capRunes, usedRunes int, calls, calledBy []string) (string, string) {
	avail := max(capRunes-usedRunes, 0)
	needCalls := sectionRunes(docCallsLabel, calls)
	needBy := sectionRunes(docCalledByLabel, calledBy)

	allotCalls, allotBy := needCalls, needBy
	if needCalls+needBy > avail {
		half := avail / 2
		switch {
		case needCalls <= half:
			allotBy = avail - needCalls
		case needBy <= half:
			allotCalls = avail - needBy
		default:
			allotCalls, allotBy = half, avail-half
		}
	}
	return section(docCallsLabel, calls, allotCalls), section(docCalledByLabel, calledBy, allotBy)
}
