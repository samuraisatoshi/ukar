// Package runbookforgeapp implements the application-layer use case that
// detects repeated ad-hoc shell operations and tracks them as
// runbookforge.RunbookCandidate rows (EP-RUNBOOK-AUTOCAPTURE). It is the
// runbook-side twin of internal/app/skillforge. This package depends only on
// domain ports (internal/domain/runbookforge, internal/domain/inference) and
// MUST NOT import internal/infra.
package runbookforgeapp

import (
	"regexp"
	"strings"
)

// ── Op-signature normalization ──────────────────────────────────────────────
//
// Normalize turns a raw command into a stable, SECRET-FREE op signature. It is
// deliberately NOT ukar-policy-shell.js's commandSkeleton: that blanks heredoc
// bodies to length-only placeholders, which both merges unrelated ops (equal
// body length) and splits real repeats (a one-char-longer host) — the heredoc
// body is exactly where op identity lives. Instead this keeps code tokens and
// replaces only volatile DATA (secrets, hosts, ports, numbers, long string
// literals) with fixed placeholders, so "same scanner, different host" hashes
// identically while a scanner and a file-reader stay distinct. The skeleton is
// persisted and sent to the (cloud-routed) LLM judge, so secret-freedom is an
// invariant, not a nicety — see the golden tests.
var (
	reSecretMask = regexp.MustCompile(`(?i)(Bearer\s+|--key-file[= ]|Authorization:\s*)\S+`)
	// Sensitive / operational assignment values (quoted or bare). Covers secrets
	// AND volatile targets (host/addr/url/...) so a probe re-run against another
	// endpoint collapses to one signature.
	reSensitiveAssign = regexp.MustCompile("(?i)\\b(\\w*(?:key|token|secret|pass|pwd|cred|auth|host|addr|server|target|url|endpoint|ip|port)\\w*)\\s*=\\s*('[^']*'|\"[^\"]*\"|`[^`]*`|\\S+)")
	// High-entropy / secret-shaped bare tokens (base64url, hex, sk-… style).
	reHighEntropy = regexp.MustCompile(`[A-Za-z0-9_-]{20,}={0,2}`)
	reIPv4        = regexp.MustCompile(`\b\d{1,3}(?:\.\d{1,3}){3}\b`)
	rePort        = regexp.MustCompile(`:\d{2,5}\b`)
	reNumber      = regexp.MustCompile(`\b\d+\b`)
	// Long string literals (>=16 chars of content) carry residual data/secrets;
	// short literals are kept as code-identity signal.
	reLongStr = regexp.MustCompile("'[^']{16,}'|\"[^\"]{16,}\"|`[^`]{16,}`")
	reWS      = regexp.MustCompile(`\s+`)
)

// Normalize applies the ordered redaction pipeline and collapses whitespace.
// Order matters: specific patterns (secrets, assignments, addresses) run before
// the broad number and long-string passes so their operands are already fixed.
func Normalize(cmd string) string {
	s := cmd
	s = reSecretMask.ReplaceAllString(s, "$1<SECRET>")
	s = reSensitiveAssign.ReplaceAllString(s, "$1=<V>")
	s = reHighEntropy.ReplaceAllString(s, "<TOK>")
	s = reIPv4.ReplaceAllString(s, "<ADDR>")
	s = rePort.ReplaceAllString(s, ":<N>")
	s = reNumber.ReplaceAllString(s, "<N>")
	s = reLongStr.ReplaceAllString(s, "<STR>")
	s = reWS.ReplaceAllString(s, " ")
	return strings.TrimSpace(s)
}

// ── Eligibility gate ────────────────────────────────────────────────────────
//
// IsSubstantialInlineOp mirrors ukar-policy.js's exec.warn-inline-program-use-
// runbook predicate (evaluated on the RAW command, as in the JS source): a
// multi-line interpreter heredoc, or an inline -c/-e program with multiple
// statements. Keeping the two predicates identical means exactly what the WARN
// policy nudges toward a runbook is what the detector captures.
var (
	reInterpHeredoc = regexp.MustCompile(`(?:python3?|node|perl|ruby)\b[^\n]*<<-?\s*['"]?[A-Za-z_]\w*`)
	reInlineCE      = regexp.MustCompile(`\s-[ce]\b`)
	reMultiSep      = regexp.MustCompile(`(?:;[^\n]*;|\n)`)
)

// IsSubstantialInlineOp reports whether cmd is a substantial inline operation
// worth tracking — the eligibility gate that keeps git status, ls and go test
// from becoming candidates.
func IsSubstantialInlineOp(cmd string) bool {
	heredocMulti := reInterpHeredoc.MatchString(cmd) && strings.Count(cmd, "\n")+1 >= 4
	inlineMulti := reInlineCE.MatchString(cmd) && reMultiSep.MatchString(cmd)
	return heredocMulti || inlineMulti
}

// ── Reviewer sample ─────────────────────────────────────────────────────────

const sampleMaxRunes = 240

// sampleFromSkeleton derives the secret-free reviewer sample from the SAME
// normalized skeleton (never a second, weaker masker), truncated for compact
// listing UIs.
func sampleFromSkeleton(skeleton string) string {
	r := []rune(skeleton)
	if len(r) <= sampleMaxRunes {
		return skeleton
	}
	return string(r[:sampleMaxRunes]) + "\u2026"
}
