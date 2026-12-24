package domainmap

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"
)

// Bounded entity documents: rules in 12-Scope-Docs/CD-RAGINDEX-ROOT-SCOPED-PRUNE.md
// (Decisions 2, 4 and 7).

const (
	// EntityDocMaxRunes caps the indexed text of one entity: at most four 512-rune chunks.
	// The head (kind, name, FQN, file, line) is never cut, so a very long file path can
	// exceed it; only the caller and callee lists give way.
	EntityDocMaxRunes = 2048
	// EntityTagMaxChars caps each of the calls and called_by tags, which every chunk of
	// the document carries a copy of.
	EntityTagMaxChars = 1024

	docCallsLabel    = " calls: "
	docCalledByLabel = " called_by: "
	docListSep       = ", "
	tagListSep       = ","
	revisionHexChars = 16
)

// EntityDoc is the indexable form of one entity.
type EntityDoc struct {
	// Content is the text to embed.
	Content string
	// Calls and CalledBy are the tag values: comma-joined, capped, ended by a marker when cut.
	Calls    string
	CalledBy string
	// Revision is a short hash of Content. Every chunk of the document carries it, so the
	// chunks of an older revision of the same entity can be told apart and removed.
	Revision string
}

// BuildEntityDoc builds the document of e. Edges are de-duplicated and sorted bytewise
// (no locale), so the same graph always yields the same bytes; when the lists do not fit,
// each keeps whole names up to its share and ends with "(+N more)".
func BuildEntityDoc(e CodeEntity, calls, calledBy []string) EntityDoc {
	head := fmt.Sprintf("%s %s %s (file: %s, line: %d)", e.Kind, e.Name, e.FQN, e.File, e.Line)
	calls, calledBy = uniqueSorted(calls), uniqueSorted(calledBy)

	callsText, calledByText := fitSections(utf8.RuneCountInString(head), calls, calledBy)
	content := head + callsText + calledByText
	return EntityDoc{
		Content:  content,
		Calls:    edgeList(calls, tagListSep, EntityTagMaxChars),
		CalledBy: edgeList(calledBy, tagListSep, EntityTagMaxChars),
		Revision: docRevision(content),
	}
}

func uniqueSorted(edges []string) []string {
	if len(edges) == 0 {
		return nil
	}
	out := append([]string(nil), edges...)
	sort.Strings(out)
	kept := out[:1]
	for _, edge := range out[1:] {
		if edge != kept[len(kept)-1] {
			kept = append(kept, edge)
		}
	}
	return kept
}

// fitSections shares the room left after the head between the two lists: each gets what it
// needs when both fit; otherwise a list shorter than half keeps all of it and the other
// takes the rest; otherwise each gets half, so neither starves the other.
func fitSections(headRunes int, calls, calledBy []string) (callsText, calledByText string) {
	avail := max(EntityDocMaxRunes-headRunes, 0)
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

func sectionRunes(label string, edges []string) int {
	if len(edges) == 0 {
		return 0
	}
	return utf8.RuneCountInString(label) + utf8.RuneCountInString(strings.Join(edges, docListSep))
}

func section(label string, edges []string, allot int) string {
	if len(edges) == 0 {
		return ""
	}
	return label + edgeList(edges, docListSep, max(allot-utf8.RuneCountInString(label), 0))
}

func moreMarker(n int) string { return fmt.Sprintf("(+%d more)", n) }

// edgeList joins edges with sep within budget runes. When they do not all fit it keeps the
// longest prefix of whole names that leaves room for the marker of what it dropped.
func edgeList(edges []string, sep string, budget int) string {
	if len(edges) == 0 {
		return ""
	}
	if utf8.RuneCountInString(strings.Join(edges, sep)) <= budget {
		return strings.Join(edges, sep)
	}
	sepRunes := utf8.RuneCountInString(sep)
	var b strings.Builder
	used, kept := 0, 0
	for i, edge := range edges {
		add := utf8.RuneCountInString(edge)
		if i > 0 {
			add += sepRunes
		}
		reserve := sepRunes + utf8.RuneCountInString(moreMarker(len(edges)-i-1))
		if used+add+reserve > budget {
			break
		}
		if i > 0 {
			b.WriteString(sep)
		}
		b.WriteString(edge)
		used += add
		kept++
	}
	if kept > 0 {
		b.WriteString(sep)
	}
	b.WriteString(moreMarker(len(edges) - kept))
	return b.String()
}

func docRevision(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])[:revisionHexChars]
}
