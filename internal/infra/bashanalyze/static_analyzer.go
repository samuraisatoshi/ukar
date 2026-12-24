package bashanalyze

import (
	"bufio"
	"bytes"
	"fmt"
	"os/exec"
	"regexp"
	"strings"

	domain "github.com/samuraisatoshi/ukar/internal/domain/bashanalyze"
)

// ── rule definitions ──────────────────────────────────────────────────────────

type rule struct {
	id       string
	category domain.CheckCategory
	severity domain.Severity
	pattern  *regexp.Regexp
	message  string
	fixHint  string
}

var securityRules = []rule{
	{
		id: "SEC001", category: domain.CategorySecurity, severity: domain.SeverityCritical,
		pattern: regexp.MustCompile(`\beval\b`),
		message: "eval executes arbitrary code — code injection risk (OWASP A03)",
		fixHint: "Replace eval with explicit command; if unavoidable, validate and sanitise input first",
	},
	{
		id: "SEC002", category: domain.CategorySecurity, severity: domain.SeverityCritical,
		pattern: regexp.MustCompile(`curl\s+[^|]*\|\s*(bash|sh)\b`),
		message: "Piping curl output directly to a shell executes untrusted remote code",
		fixHint: "Download to a temp file, verify checksum, then execute",
	},
	{
		id: "SEC003", category: domain.CategorySecurity, severity: domain.SeverityHigh,
		pattern: regexp.MustCompile(`(?i)(password|passwd|secret|api_key|token)\s*=\s*['"]?[A-Za-z0-9+/]{8,}`),
		message: "Possible hardcoded credential detected",
		fixHint: "Use environment variables or a secrets manager; never hardcode credentials",
	},
	{
		id: "SEC004", category: domain.CategorySecurity, severity: domain.SeverityHigh,
		pattern: regexp.MustCompile(`\brm\s+-rf?\s+/`),
		message: "Recursive delete from root path is extremely destructive",
		fixHint: "Restrict path; assert variable is non-empty before rm -rf",
	},
	{
		id: "SEC005", category: domain.CategorySecurity, severity: domain.SeverityMedium,
		pattern: regexp.MustCompile(`\$\([^)]*\bwget\b[^)]*\)\s*\|\s*(bash|sh)\b`),
		message: "Piping wget output to a shell executes untrusted remote code",
		fixHint: "Download to file, verify integrity, then execute",
	},
	{
		id: "SEC006", category: domain.CategorySecurity, severity: domain.SeverityMedium,
		pattern: regexp.MustCompile(`chmod\s+[0-9]*7[0-9]*\s`),
		message: "World-writable permission detected",
		fixHint: "Use least-privilege permissions (e.g. 0755 for executables, 0644 for data files)",
	},
}

var portabilityRules = []rule{
	{
		id: "PORT001", category: domain.CategoryPortability, severity: domain.SeverityMedium,
		pattern: regexp.MustCompile(`^#!\s*/bin/bash`),
		message: "Shebang uses /bin/bash — not portable on systems where bash is not in /bin",
		fixHint: "Use #!/usr/bin/env bash for portability",
	},
	{
		id: "PORT002", category: domain.CategoryPortability, severity: domain.SeverityLow,
		pattern: regexp.MustCompile(`\[\[`),
		message: "[[ is a bash-specific construct not available in POSIX sh",
		fixHint: "Use [ ] for POSIX compatibility, or ensure #!/usr/bin/env bash shebang",
	},
	{
		id: "PORT003", category: domain.CategoryPortability, severity: domain.SeverityLow,
		pattern: regexp.MustCompile(`\bsource\b`),
		message: "'source' is a bash-ism; POSIX sh uses '.' (dot)",
		fixHint: "Replace 'source file' with '. file' for POSIX compatibility",
	},
}

var bestPracticeRules = []rule{
	{
		id: "BP001", category: domain.CategoryBestPractice, severity: domain.SeverityLow,
		pattern: regexp.MustCompile(`^\s*[^#]*\$[A-Za-z_][A-Za-z0-9_]*[^"]`),
		message: "Unquoted variable expansion may cause word splitting or globbing",
		fixHint: `Quote variable expansions: "$VAR" instead of $VAR`,
	},
	{
		id: "BP002", category: domain.CategoryBestPractice, severity: domain.SeverityInfo,
		pattern: regexp.MustCompile(`(^|\s)cd\s*$`),
		message: "cd without a target directory — likely a typo",
		fixHint: "Specify target: cd /path/to/dir",
	},
}

// ── StaticAnalyzer ────────────────────────────────────────────────────────────

// StaticAnalyzer implements domain.AnalyzerPort with pure-Go regex rules + optional shellcheck.
type StaticAnalyzer struct {
	shellcheckPath string // resolved at construction; empty = not available
}

// NewStaticAnalyzer creates a StaticAnalyzer, probing for shellcheck in PATH.
func NewStaticAnalyzer() *StaticAnalyzer {
	path, _ := exec.LookPath("shellcheck")
	return &StaticAnalyzer{shellcheckPath: path}
}

// Analyze runs static checks against the provided script content.
func (a *StaticAnalyzer) Analyze(input *domain.BashAnalyzeInput) (*domain.BashAnalyzeResult, error) {
	if strings.TrimSpace(input.Content) == "" {
		return nil, fmt.Errorf("content is required")
	}

	activeCategories := resolveCategories(input.Checks)
	var findings []domain.BashAnalyzeFinding

	// Line-by-line regex analysis
	scanner := bufio.NewScanner(strings.NewReader(input.Content))
	lineNum := 0
	for scanner.Scan() {
		lineNum++
		line := scanner.Text()
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "#") {
			continue // skip comments
		}
		findings = append(findings, runRules(securityRules, line, lineNum, domain.CategorySecurity, activeCategories)...)
		findings = append(findings, runRules(portabilityRules, line, lineNum, domain.CategoryPortability, activeCategories)...)
		// BP001 is too noisy for a generic rule; only check BP002+
		findings = append(findings, runRules(bestPracticeRules[1:], line, lineNum, domain.CategoryBestPractice, activeCategories)...)
	}

	// Optional shellcheck pass
	shellcheckRan := false
	if a.shellcheckPath != "" && (len(activeCategories) == 0 || activeCategories[string(domain.CategorySecurity)]) {
		scFindings, err := runShellcheck(a.shellcheckPath, input.Content)
		if err == nil {
			findings = append(findings, scFindings...)
			shellcheckRan = true
		}
	}

	score := computeScore(findings)
	return &domain.BashAnalyzeResult{
		ScriptPath:    input.ScriptPath,
		Findings:      findings,
		Score:         score,
		Summary:       buildSummary(findings, score),
		ShellcheckRan: shellcheckRan,
	}, nil
}

// ── helpers ───────────────────────────────────────────────────────────────────

func resolveCategories(checks []string) map[string]bool {
	if len(checks) == 0 {
		return nil // nil = all
	}
	m := make(map[string]bool, len(checks))
	for _, c := range checks {
		m[strings.ToLower(c)] = true
	}
	return m
}

func runRules(rules []rule, line string, lineNum int, cat domain.CheckCategory, active map[string]bool) []domain.BashAnalyzeFinding {
	if active != nil && !active[string(cat)] {
		return nil
	}
	var out []domain.BashAnalyzeFinding
	for _, r := range rules {
		loc := r.pattern.FindStringIndex(line)
		if loc == nil {
			continue
		}
		matched := line[loc[0]:loc[1]]
		if len(matched) > 80 {
			matched = matched[:80] + "…"
		}
		out = append(out, domain.BashAnalyzeFinding{
			Severity:    r.severity,
			Category:    r.category,
			Rule:        r.id,
			Line:        lineNum,
			Column:      loc[0] + 1,
			Message:     r.message,
			FixHint:     r.fixHint,
			MatchedText: matched,
		})
	}
	return out
}

// runShellcheck pipes content to shellcheck and parses GCC-style output.
func runShellcheck(scPath, content string) ([]domain.BashAnalyzeFinding, error) {
	cmd := exec.Command(scPath, "--format=gcc", "-") // #nosec G204 — path from LookPath
	cmd.Stdin = strings.NewReader(content)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	_ = cmd.Run() // non-zero exit = findings; ignore error

	var findings []domain.BashAnalyzeFinding
	scanner := bufio.NewScanner(&out)
	scLine := regexp.MustCompile(`^-:(\d+):\d+:\s+(error|warning|note):\s+(.+)\s+\[SC(\d+)\]`)
	for scanner.Scan() {
		m := scLine.FindStringSubmatch(scanner.Text())
		if m == nil {
			continue
		}
		lineNum := 0
		fmt.Sscanf(m[1], "%d", &lineNum)
		sev := domain.SeverityInfo
		switch m[2] {
		case "error":
			sev = domain.SeverityHigh
		case "warning":
			sev = domain.SeverityMedium
		}
		findings = append(findings, domain.BashAnalyzeFinding{
			Severity: sev,
			Category: domain.CategorySecurity,
			Rule:     "SC" + m[4],
			Line:     lineNum,
			Message:  m[3],
		})
	}
	return findings, nil
}

func computeScore(findings []domain.BashAnalyzeFinding) int {
	score := 100
	for _, f := range findings {
		switch f.Severity {
		case domain.SeverityCritical:
			score -= 25
		case domain.SeverityHigh:
			score -= 15
		case domain.SeverityMedium:
			score -= 8
		case domain.SeverityLow:
			score -= 3
		case domain.SeverityInfo:
			score -= 1
		}
	}
	if score < 0 {
		score = 0
	}
	return score
}

func buildSummary(findings []domain.BashAnalyzeFinding, score int) string {
	if len(findings) == 0 {
		return "No issues found. Score: 100/100."
	}
	counts := map[domain.Severity]int{}
	for _, f := range findings {
		counts[f.Severity]++
	}
	var parts []string
	for _, sev := range []domain.Severity{domain.SeverityCritical, domain.SeverityHigh, domain.SeverityMedium, domain.SeverityLow, domain.SeverityInfo} {
		if n := counts[sev]; n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", n, strings.ToLower(string(sev))))
		}
	}
	return fmt.Sprintf("%d finding(s): %s. Score: %d/100.", len(findings), strings.Join(parts, ", "), score)
}
