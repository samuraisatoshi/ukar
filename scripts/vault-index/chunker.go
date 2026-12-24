package main

import (
	"strconv"
	"strings"
)

// vaultSkipTypes lists content_type values that should not be indexed.
// Adding a type here is sufficient to exclude it — no code change needed.
var vaultSkipTypes = map[string]bool{
	"daily-note": true,
}

// chunkDocument splits a vault document into index-ready chunks.
//
//	scope-doc:  1 summary chunk (body up to the first H2, else first 500 chars)
//	            + 1 chunk per "## " (H2) section.
//	skipped:    content_type in vaultSkipTypes, or frontmatter noindex=true → nil.
//	all others: 1 full-text chunk carrying the original body.
//
// Every emitted chunk inherits base.Metadata plus chunk_type/section_title/
// section_index, keeps base.Source for provenance, and records doc_id=base.ID
// so a chunk always points back to its origin document.
func chunkDocument(base document, contentType string, front map[string]string, body string) []document {
	if vaultSkipTypes[contentType] || front["noindex"] == "true" {
		return nil
	}
	switch contentType {
	case "scope-doc":
		return scopeDocChunks(base, body)
	default:
		return []document{withChunkMeta(base, base.ID, base.Text, "full", "", 0)}
	}
}

// scopeDocChunks builds the summary chunk plus one chunk per H2 section.
func scopeDocChunks(base document, body string) []document {
	var summary string
	if idx := indexOfH2(body); idx >= 0 {
		summary = strings.TrimSpace(body[:idx])
	} else {
		summary = strings.TrimSpace(body)
		if len(summary) > 500 {
			summary = summary[:500]
		}
	}

	docs := []document{
		withChunkMeta(base, base.ID+"#summary", summary, "summary", "summary", 0),
	}
	for i, s := range splitByH2(body) {
		text := strings.TrimSpace(s.heading + "\n" + s.content)
		title := strings.TrimSpace(strings.TrimPrefix(s.heading, "## "))
		docs = append(docs, withChunkMeta(base, base.ID+"#s"+strconv.Itoa(i), text, "section", title, i))
	}
	return docs
}

// splitByH2 splits a markdown body at "## " (H2) headings. It returns one pair
// per section: heading is the trimmed "## ..." line, content is the text from
// just after the heading up to (not including) the next H2. Any preamble before
// the first H2 is dropped here — it is captured separately as the summary.
func splitByH2(body string) []struct{ heading, content string } {
	var out []struct{ heading, content string }
	var heading string
	var buf []string
	have := false

	flush := func() {
		if !have {
			return
		}
		out = append(out, struct{ heading, content string }{
			heading: heading,
			content: strings.TrimRight(strings.Join(buf, "\n"), "\n"),
		})
		buf = nil
	}

	for _, line := range strings.Split(body, "\n") {
		if isH2(line) {
			flush()
			heading = strings.TrimSpace(line)
			have = true
			continue
		}
		if have {
			buf = append(buf, line)
		}
	}
	flush()
	return out
}

// isH2 reports whether a line is an H2 heading ("## " prefix, but not "### ").
func isH2(line string) bool {
	t := strings.TrimRight(line, " \t")
	return strings.HasPrefix(t, "## ") && !strings.HasPrefix(t, "### ")
}

// indexOfH2 returns the byte offset of the first H2 heading line in body, or -1
// if there is none. Mirrors isH2's line-start detection for the summary cut.
func indexOfH2(body string) int {
	if strings.HasPrefix(body, "## ") && !strings.HasPrefix(body, "### ") {
		return 0
	}
	if i := strings.Index(body, "\n## "); i >= 0 {
		return i + 1
	}
	return -1
}

// withChunkMeta clones base.Metadata, layers on the chunk-specific keys, and
// returns a chunk document that keeps base.Source for provenance and doc_id for
// back-reference to the origin document.
func withChunkMeta(base document, id, text, chunkType, sectionTitle string, sectionIndex int) document {
	meta := make(map[string]string, len(base.Metadata)+4)
	for k, v := range base.Metadata {
		meta[k] = v
	}
	meta["chunk_type"] = chunkType
	meta["section_title"] = sectionTitle
	meta["section_index"] = strconv.Itoa(sectionIndex)
	meta["doc_id"] = base.ID
	return document{
		ID:       id,
		Source:   base.Source,
		Text:     text,
		Metadata: meta,
	}
}

