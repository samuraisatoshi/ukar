package oracledigest

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// BackfillResult reports the outcome of one guide's digest-guide generation.
type BackfillResult struct {
	GuideSlug         string
	DigestGuidePath   string
	SectionsProcessed int
}

// BackfillService builds a companion "<slug>-digest.md" guide from an
// existing Oracle guide: every H2 section keeps its EXACT original slug (no
// renaming), but non-example sections get their body replaced by a
// DigestService-generated paragraph; "-example" sections are copied
// verbatim (code samples are already cheap to embed and, for domain=tools
// guides, oracle.audit's canonical-section check requires every tool's
// -example sibling to exist -- renaming or dropping sections would fail
// that check or silently skip real guide coverage). The companion file
// follows the exact same frontmatter + H2 convention every other Oracle
// guide uses (title/domain/related_tools/tags/search_phrases all copied
// from the source), so oracle.reindex and oracle.audit accept it unchanged
// -- no indexing or chunker code is touched by this package
// (CD-ORACLE-DIGEST-BACKFILL).
type BackfillService struct {
	digest    *DigestService
	guidesDir string
}

// NewBackfillService builds a BackfillService backed by digest, reading and
// writing guides under guidesDir (docs/oracle-guides/ in practice).
func NewBackfillService(digest *DigestService, guidesDir string) *BackfillService {
	return &BackfillService{digest: digest, guidesDir: guidesDir}
}

// BackfillGuide reads guidesDir/<slug>.md, digests every non-example H2
// section (copying -example sections verbatim), and writes
// guidesDir/<slug>-digest.md. A digest-generation failure on any section
// aborts the whole guide (no partial/garbage file is ever written) and
// propagates the error unchanged -- never masked. SectionsProcessed counts
// only digested sections, not verbatim -example copies.
func (s *BackfillService) BackfillGuide(ctx context.Context, slug string) (BackfillResult, error) {
	data, err := os.ReadFile(filepath.Join(s.guidesDir, slug+".md"))
	if err != nil {
		return BackfillResult{}, fmt.Errorf("oracledigest: backfill: read guide %q: %w", slug, err)
	}
	doc := string(data)

	fm := parseSourceFrontmatter(doc)
	allSlugs := listAllSectionSlugs(doc)
	if len(allSlugs) == 0 {
		return BackfillResult{}, fmt.Errorf("oracledigest: backfill: guide %q has no sections", slug)
	}

	sections := make([]assembledSection, 0, len(allSlugs))
	digested := 0
	for _, sec := range allSlugs {
		body, ok := extractSection(doc, sec)
		if !ok || body == "" {
			continue
		}
		if strings.HasSuffix(sec, "-example") {
			sections = append(sections, assembledSection{Slug: sec, Body: body})
			continue
		}
		d, err := s.digest.Generate(ctx, body)
		if err != nil {
			return BackfillResult{}, fmt.Errorf("oracledigest: backfill: guide %q section %q: %w", slug, sec, err)
		}
		sections = append(sections, assembledSection{Slug: sec, Body: d})
		digested++
	}

	md := AssembleDigestGuide(fm, sections)
	destPath := filepath.Join(s.guidesDir, slug+"-digest.md")
	if err := os.WriteFile(destPath, []byte(md), 0o644); err != nil {
		return BackfillResult{}, fmt.Errorf("oracledigest: backfill: write %q: %w", destPath, err)
	}

	return BackfillResult{GuideSlug: slug, DigestGuidePath: destPath, SectionsProcessed: digested}, nil
}

// sourceFrontmatter holds the frontmatter fields copied verbatim from the
// source guide into its digest-guide companion: title/domain (both required
// by oracle.audit), related_tools/tags (so the digest-guide's chunks get the
// SAME CD-1167 lexical boost eligibility as the source -- a digest is only
// useful if it can actually win the ranking it's competing in), and the raw
// search_phrases block (also required by oracle.audit, >= 3 entries).
type sourceFrontmatter struct {
	Title              string
	Domain             string
	RelatedTools       string // raw "[...]" value, copied as-is
	Tags               string // raw "[...]" value, copied as-is
	SearchPhrasesBlock string // raw "search_phrases:\n  - ...\n  - ..." block, copied as-is
}

// parseSourceFrontmatter reads title/domain/related_tools/tags/search_phrases
// from the raw frontmatter block preceding the first H2 heading. Deliberately
// independent from chunker.OracleChunker's extractOracleFrontmatter -- same
// grammar, different consumer, not worth coupling for ~25 lines.
func parseSourceFrontmatter(doc string) sourceFrontmatter {
	var fm sourceFrontmatter
	var phraseLines []string
	inPhrases := false
	for _, line := range strings.Split(doc, "\n") {
		if strings.HasPrefix(line, "## ") {
			break
		}
		trimmed := strings.TrimSpace(line)
		if inPhrases {
			if strings.HasPrefix(trimmed, "- ") {
				phraseLines = append(phraseLines, line)
				continue
			}
			inPhrases = false
		}
		if trimmed == "search_phrases:" {
			inPhrases = true
			phraseLines = append(phraseLines, line)
			continue
		}
		idx := strings.Index(trimmed, ":")
		if idx <= 0 {
			continue
		}
		key := strings.TrimSpace(trimmed[:idx])
		val := strings.TrimSpace(trimmed[idx+1:])
		switch key {
		case "title":
			fm.Title = val
		case "domain":
			fm.Domain = val
		case "related_tools":
			fm.RelatedTools = val
		case "tags":
			fm.Tags = val
		}
	}
	fm.SearchPhrasesBlock = strings.Join(phraseLines, "\n")
	return fm
}

// listAllSectionSlugs returns every H2 section slug in doc, in order
// (including "-example" sections -- BackfillGuide copies those verbatim
// rather than digesting them, but still needs them present so domain=tools
// guides keep their canonical 4-section structure intact).
func listAllSectionSlugs(doc string) []string {
	var slugs []string
	for _, line := range strings.Split(doc, "\n") {
		if !strings.HasPrefix(line, "## ") {
			continue
		}
		if slug := strings.TrimSpace(strings.TrimPrefix(line, "## ")); slug != "" {
			slugs = append(slugs, slug)
		}
	}
	return slugs
}

// extractSection returns the raw markdown body under "## slug" in doc,
// stopping at the next H2 heading. Deliberately independent from
// chunker.OracleChunker, oracleguide.Reader and httpapi.extractGuideSection
// -- three other layers already have the identical ~15-line need; none is
// worth coupling to for this (same call made in CD-ORACLE-GUIDE-RENDERER's
// and CD-ORACLE-DIGEST-GENERATOR's grooming).
func extractSection(doc, slug string) (body string, ok bool) {
	marker := "## " + slug
	lines := strings.Split(doc, "\n")
	start := -1
	for i, ln := range lines {
		if ln == marker {
			start = i + 1
			break
		}
	}
	if start == -1 {
		return "", false
	}
	end := len(lines)
	for i := start; i < len(lines); i++ {
		if strings.HasPrefix(lines[i], "## ") {
			end = i
			break
		}
	}
	return strings.TrimSpace(strings.Join(lines[start:end], "\n")), true
}

// assembledSection pairs a section's EXACT original slug with the body that
// goes under it in the digest-guide: the LLM digest for a normal section, or
// the verbatim original text for an "-example" section.
type assembledSection struct {
	Slug string
	Body string
}

// AssembleDigestGuide builds the full markdown text of a digest-guide: the
// copied frontmatter (title gets an " (agent digest)" suffix so a human
// browsing docs/oracle-guides/ can tell the two apart at a glance; domain,
// related_tools, tags and the search_phrases block are copied unchanged),
// then one "## <slug>" section per entry in sections, in original order and
// under its EXACT original slug. Pure function (no I/O), so the format can
// be verified without touching disk or an LLM.
func AssembleDigestGuide(fm sourceFrontmatter, sections []assembledSection) string {
	var b strings.Builder
	if fm.Title != "" {
		b.WriteString("title: " + fm.Title + " (agent digest)\n")
	}
	if fm.Domain != "" {
		b.WriteString("domain: " + fm.Domain + "\n")
	}
	if fm.RelatedTools != "" {
		b.WriteString("related_tools: " + fm.RelatedTools + "\n")
	}
	if fm.Tags != "" {
		b.WriteString("tags: " + fm.Tags + "\n")
	}
	if fm.SearchPhrasesBlock != "" {
		b.WriteString(fm.SearchPhrasesBlock + "\n")
	}
	b.WriteString("\n")
	for i, sec := range sections {
		if i > 0 {
			b.WriteString("\n")
		}
		b.WriteString("## " + sec.Slug + "\n\n")
		b.WriteString(sec.Body + "\n")
	}
	return b.String()
}
