package vaultops

import "strings"

// NarrativeSection is a section of a document identified as free-form
// decision/risk/rationale narrative by Analyze's guardrail (see
// narrativeHeadingKeywords in engine.go) — never proposed for S1 removal, but
// a candidate for CT-COMPRESS-2's S2 LLM-assisted condensation.
type NarrativeSection struct {
	Heading string
	// StartLine is the 1-indexed heading line (never 0: isNarrativeHeading("")
	// is always false, so the headless preamble is never narrative).
	StartLine int
	EndLine   int
	// Text is the section's heading plus body, verbatim, exactly as it
	// appears in the source document.
	Text string
}

// NarrativeSections returns every section of docText whose heading matches
// the narrative-keyword guardrail — the same sections Analyze always skips.
// vaultops itself never judges or rewrites these; CT-COMPRESS-2's S2 stage
// calls an LLM to decide, per section, whether to condense or keep.
func NarrativeSections(docText string) []NarrativeSection {
	var out []NarrativeSection
	for _, sec := range parseSections(strings.Split(docText, "\n")) {
		if !isNarrativeHeading(sec.Heading) {
			continue
		}
		text := sec.Heading
		if body := strings.Join(sec.Lines, "\n"); body != "" {
			text += "\n" + body
		}
		out = append(out, NarrativeSection{
			Heading: sec.Heading, StartLine: sec.StartLine, EndLine: sec.EndLine, Text: text,
		})
	}
	return out
}

