package releasegov

import (
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// Finding severity constants.
const (
	SeverityCritical = "critical"
	SeverityHigh     = "high"
	SeverityMedium   = "medium"
)

// Finding describes one deterministic release-gate violation without copying matched secret values.
type Finding struct {
	Check    string `json:"check"`
	Severity string `json:"severity"`
	Path     string `json:"path,omitempty"`
	Line     int    `json:"line,omitempty"`
	Rule     string `json:"rule"`
	Message  string `json:"message"`
}

type secretRule struct {
	name string
	re   *regexp.Regexp
}

var (
	secretRules = []secretRule{
		{name: "aws_access_key", re: regexp.MustCompile(`(?:AKIA|ASIA)[0-9A-Z]{16}`)},
		{name: "github_token", re: regexp.MustCompile(`gh[pousr]_[A-Za-z0-9]{20,}`)},
		{name: "api_sk_token", re: regexp.MustCompile(`\bsk-[A-Za-z0-9]{20,}`)},
		{name: "slack_token", re: regexp.MustCompile(`xox[baprs]-[A-Za-z0-9-]{10,}`)},
		{name: "private_key_block", re: regexp.MustCompile(`-----BEGIN (?:RSA |EC |OPENSSH )?PRIVATE KEY-----`)},
	}
	reTSNetHost = regexp.MustCompile(`(?i)\b([A-Za-z0-9-]+(?:\.[A-Za-z0-9-]+)*\.ts\.net)\b`)
	reTSCGNAT   = regexp.MustCompile(`\b(100\.(?:6[4-9]|[7-9]\d|1[01]\d|12[0-7])\.\d{1,3}\.\d{1,3})\b`)
	reUserPath  = regexp.MustCompile(`(?i)(?:/Users/|/home/|C:\\\\?Users\\\\?)([A-Za-z0-9._-]+)`)
	reHunkHdr   = regexp.MustCompile(`^@@ -\d+(?:,\d+)? \+(\d+)(?:,\d+)? @@`)

	defaultPlaceholders = []string{
		"example", "placeholder", "redacted", "dummy", "fake",
		"your-", "<your", "xxxx", "00000000", "test-token",
		"test_token", "hygiene:synthetic-test-fixture",
	}
	defaultTSNetHosts = map[string]bool{
		"example.ts.net":         true,
		"host.ts.net":            true,
		"machine.tailnet.ts.net": true,
		"my-mac.tailnet.ts.net":  true,
		"demo.tailnet.ts.net":    true,
		"evil.ts.net":            true,
		"example.tailnet.ts.net": true,
	}
	defaultLocalUsers = map[string]bool{
		"alice": true, "bob": true, "dev": true, "me": true,
		"runner": true, "runneradmin": true, "someone": true,
		"u": true, "user": true, "x": true, "you": true,
	}
	skipFiles = map[string]bool{
		"go.sum":                         true,
		"scripts/public-hygiene-gate.sh": true,
		"internal/infra/webui/assets/xterm.js": true,
	}
	skipBinaryExts = map[string]bool{
		".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".ico": true,
		".svg": true, ".webp": true, ".woff": true, ".woff2": true, ".ttf": true,
		".eot": true, ".pdf": true, ".zip": true, ".gz": true, ".tar": true,
		".tgz": true, ".exe": true, ".dll": true, ".so": true, ".dylib": true,
		".bin": true, ".db": true, ".sqlite": true, ".sqlite3": true, ".pyc": true,
		".o": true, ".a": true,
	}
)

const syntheticMarker = "hygiene:synthetic-test-fixture"

// CheckForbiddenPaths checks tracked repository paths against p.ForbiddenPaths.
func CheckForbiddenPaths(trackedPaths []string, p Policy) []Finding {
	var out []Finding
	for _, tp := range trackedPaths {
		clean := filepath.ToSlash(tp)
		base := path.Base(clean)
		for _, forb := range p.ForbiddenPaths {
			pat := filepath.ToSlash(strings.TrimSpace(forb))
			if clean == pat || strings.HasPrefix(clean, pat+"/") || base == pat {
				out = append(out, Finding{
					Check:    "forbidden_path",
					Severity: SeverityCritical,
					Path:     clean,
					Rule:     "forbidden_path",
					Message:  "tracked file matches a forbidden path rule",
				})
				break
			}
		}
	}
	return out
}

// ScanUnifiedDiff scans every added line in a unified diff without echoing sensitive values.
func ScanUnifiedDiff(commitSHA, diffText string, p Policy) []Finding {
	var out []Finding
	curFile := ""
	nextLine := 0
	for _, raw := range strings.Split(diffText, "\n") {
		if strings.HasPrefix(raw, "+++ b/") {
			curFile = strings.TrimPrefix(raw, "+++ b/")
			continue
		}
		if strings.HasPrefix(raw, "+++ /dev/null") {
			curFile = ""
			continue
		}
		if m := reHunkHdr.FindStringSubmatch(raw); m != nil {
			n, _ := strconv.Atoi(m[1])
			nextLine = n
			continue
		}
		if strings.HasPrefix(raw, "+") && !strings.HasPrefix(raw, "+++") {
			if curFile != "" && !isSkippedPath(curFile, p) {
				out = append(out, scanLine(curFile, nextLine, raw[1:], commitSHA, p)...)
			}
			nextLine++
			continue
		}
		if !strings.HasPrefix(raw, "-") {
			nextLine++
		}
	}
	return out
}

// ScanLines scans explicit file lines with 1-based line numbers.
func ScanLines(filePath string, lines []string, p Policy) []Finding {
	if isSkippedPath(filePath, p) {
		return nil
	}
	var out []Finding
	for i, line := range lines {
		out = append(out, scanLine(filePath, i+1, line, "", p)...)
	}
	return out
}

func isSkippedPath(filePath string, p Policy) bool {
	fp := filepath.ToSlash(filePath)
	if skipFiles[fp] || strings.HasSuffix(fp, ".min.js") {
		return true
	}
	if skipBinaryExts[strings.ToLower(path.Ext(fp))] {
		return true
	}
	for _, pat := range p.AllowlistPaths {
		if fp == pat {
			return true
		}
		if ok, err := path.Match(pat, fp); err == nil && ok {
			return true
		}
	}
	return false
}

func scanLine(filePath string, lineNo int, line, commitSHA string, p Policy) []Finding {
	var out []Finding
	lower := strings.ToLower(line)
	loc := ""
	if len(commitSHA) >= 7 {
		loc = " in commit " + commitSHA[:7]
	}

	if !hasAnyPlaceholder(lower) {
		for _, r := range secretRules {
			if r.re.MatchString(line) {
				out = append(out, Finding{
					Check:    "secrets",
					Severity: SeverityCritical,
					Path:     filePath,
					Line:     lineNo,
					Rule:     r.name,
					Message:  "secret-shaped value detected" + loc,
				})
			}
		}
	}

	if strings.Contains(lower, syntheticMarker) {
		return out
	}

	for _, m := range reTSNetHost.FindAllStringSubmatch(line, -1) {
		host := strings.ToLower(m[1])
		if !isAllowedValue(host, defaultTSNetHosts, p.AllowedTSNetHosts) {
			out = append(out, Finding{
				Check:    "tailscale",
				Severity: SeverityHigh,
				Path:     filePath,
				Line:     lineNo,
				Rule:     "non_placeholder_ts_net",
				Message:  "non-placeholder Tailscale hostname detected" + loc,
			})
			break
		}
	}
	for _, m := range reTSCGNAT.FindAllStringSubmatch(line, -1) {
		if !strings.HasPrefix(m[1], "100.64.0.") {
			out = append(out, Finding{
				Check:    "tailscale",
				Severity: SeverityHigh,
				Path:     filePath,
				Line:     lineNo,
				Rule:     "non_doc_tailscale_cgnat",
				Message:  "non-documentation Tailscale CGNAT address detected" + loc,
			})
			break
		}
	}
	for _, m := range reUserPath.FindAllStringSubmatch(line, -1) {
		user := strings.ToLower(m[1])
		if !isAllowedValue(user, defaultLocalUsers, p.AllowedLocalUsers) && strings.Trim(user, ".") != "" {
			out = append(out, Finding{
				Check:    "local_paths",
				Severity: SeverityHigh,
				Path:     filePath,
				Line:     lineNo,
				Rule:     "local_user_path",
				Message:  "personal local user filesystem path detected" + loc,
			})
			break
		}
	}
	return out
}

func hasAnyPlaceholder(lower string) bool {
	for _, ph := range defaultPlaceholders {
		if strings.Contains(lower, ph) {
			return true
		}
	}
	return false
}

func isAllowedValue(val string, defaults map[string]bool, extra []string) bool {
	if defaults[val] {
		return true
	}
	for _, e := range extra {
		if strings.EqualFold(strings.TrimSpace(e), val) {
			return true
		}
	}
	return false
}
