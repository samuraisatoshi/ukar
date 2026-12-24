package secsurfaceapp

// detect_leak_guard.go — pure-Go leak_guard detector for secrets, Tailscale hosts/IPs, and local user paths (CD-RELGOV-01).
// Evidence records only path:line and rule name, never matched secret or host values.

import (
	"bytes"
	"context"
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/secsurface"
)

type leakRule struct {
	name string
	re   *regexp.Regexp
}

var (
	leakSecretRules = []leakRule{
		{name: "aws_access_key", re: regexp.MustCompile(`(?:AKIA|ASIA)[0-9A-Z]{16}`)},
		{name: "github_token", re: regexp.MustCompile(`gh[pousr]_[A-Za-z0-9]{20,}`)},
		{name: "api_sk_token", re: regexp.MustCompile(`\bsk-[A-Za-z0-9]{20,}`)},
		{name: "slack_token", re: regexp.MustCompile(`xox[baprs]-[A-Za-z0-9-]{10,}`)},
		{name: "private_key_block", re: regexp.MustCompile(`-----BEGIN (?:RSA |EC |OPENSSH )?PRIVATE KEY-----`)},
	}
	reTailscaleHost = regexp.MustCompile(`(?i)\b([A-Za-z0-9-]+(?:\.[A-Za-z0-9-]+)*\.ts\.net)\b`)
	reTailscaleCGNA = regexp.MustCompile(`\b(100\.(?:6[4-9]|[7-9]\d|1[01]\d|12[0-7])\.\d{1,3}\.\d{1,3})\b`)
	reLocalUserPath = regexp.MustCompile(`(?i)(?:/Users/|/home/|C:\\\\?Users\\\\?)([A-Za-z0-9._-]+)`)

	leakBinaryExts = map[string]bool{
		".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".ico": true,
		".svg": true, ".webp": true, ".woff": true, ".woff2": true, ".ttf": true,
		".eot": true, ".pdf": true, ".zip": true, ".gz": true, ".tar": true,
		".tgz": true, ".exe": true, ".dll": true, ".so": true, ".dylib": true,
		".bin": true, ".db": true, ".sqlite": true, ".sqlite3": true, ".pyc": true,
		".o": true, ".a": true,
	}

	leakSkipPrefixes = []string{"node_modules/", "dist/", ".git/", "vendor/"}
	leakSkipFiles    = map[string]bool{
		"go.sum":                         true,
		"scripts/public-hygiene-gate.sh": true,
		"internal/infra/webui/assets/xterm.js": true,
	}

	leakPlaceholders = []string{
		"example", "placeholder", "redacted", "dummy", "fake",
		"your-", "<your", "xxxx", "00000000", "test-token",
		"test_token", "hygiene:synthetic-test-fixture",
	}

	allowedTSNetHosts = map[string]bool{
		"example.ts.net":         true,
		"host.ts.net":            true,
		"machine.tailnet.ts.net": true,
		"my-mac.tailnet.ts.net":  true,
		"demo.tailnet.ts.net":    true,
		"evil.ts.net":            true,
		"example.tailnet.ts.net": true,
	}

	allowedLocalUsers = map[string]bool{
		"alice": true, "bob": true, "dev": true, "me": true,
		"runner": true, "runneradmin": true, "someone": true,
		"u": true, "user": true, "x": true, "you": true,
	}
)

const leakSyntheticMarker = "hygiene:synthetic-test-fixture"

type leakGuardDetector struct {
	tree  TreeReader
	files []secsurface.TreeFile
}

type batchTreeReader interface {
	ReadBatch(ctx context.Context, files []secsurface.TreeFile) (map[string][]byte, error)
}

func (d *leakGuardDetector) Detect(ctx context.Context, _ secsurface.Target, c secsurface.Check) secsurface.DetectorResult {
	if d.tree == nil {
		return secsurface.DetectorResult{Err: fmt.Errorf("leak_guard: no tree reader")}
	}
	category := c.Detector.Params["category"]
	var candidates []secsurface.TreeFile
	for _, f := range d.files {
		if !shouldSkipLeakFile(f) {
			candidates = append(candidates, f)
		}
	}
	var batch map[string][]byte
	if br, ok := d.tree.(batchTreeReader); ok && len(candidates) > 0 {
		var err error
		if batch, err = br.ReadBatch(ctx, candidates); err != nil {
			return secsurface.DetectorResult{Err: fmt.Errorf("leak_guard %s: %w", c.ID, err)}
		}
	}
	var hits []string
	scanned := 0
	for _, f := range candidates {
		var b []byte
		if batch != nil {
			b = batch[f.Path]
		} else {
			var err error
			if b, err = d.tree.ReadFile(ctx, f); err != nil {
				return secsurface.DetectorResult{Err: fmt.Errorf("leak_guard %s: %w", c.ID, err)}
			}
		}
		if isBinarySample(b) {
			continue
		}
		scanned++
		hits = append(hits, scanLeakContent(category, f.Path, b)...)
	}
	if len(hits) > 0 {
		return secsurface.DetectorResult{Outcomes: []secsurface.Outcome{{
			Subject:  secsurface.SubjectCommit,
			Verdict:  secsurface.VerdictFail,
			Evidence: capped(hits),
		}}}
	}
	return secsurface.DetectorResult{Outcomes: []secsurface.Outcome{{
		Subject:  secsurface.SubjectCommit,
		Verdict:  secsurface.VerdictPass,
		Evidence: []string{fmt.Sprintf("no %s leaks in %d files", category, scanned)},
	}}}
}

func shouldSkipLeakFile(f secsurface.TreeFile) bool {
	if f.Size > secsurface.MaxMarkerRead {
		return true
	}
	if leakSkipFiles[f.Path] || strings.HasSuffix(f.Path, ".min.js") {
		return true
	}
	if leakBinaryExts[strings.ToLower(filepath.Ext(f.Path))] {
		return true
	}
	for _, pfx := range leakSkipPrefixes {
		if strings.HasPrefix(f.Path, pfx) {
			return true
		}
	}
	return false
}

func isBinarySample(b []byte) bool {
	n := len(b)
	if n > 512 {
		n = 512
	}
	return bytes.IndexByte(b[:n], 0) >= 0
}

func scanLeakContent(category, path string, b []byte) []string {
	var hits []string
	lines := bytes.Split(b, []byte("\n"))
	for i, raw := range lines {
		line := string(raw)
		lower := strings.ToLower(line)
		lineNo := strconv.Itoa(i + 1)
		switch category {
		case secsurface.LeakCategorySecrets:
			if hasPlaceholder(lower) {
				continue
			}
			for _, rule := range leakSecretRules {
				if rule.re.MatchString(line) {
					hits = append(hits, path+":"+lineNo+" ("+rule.name+")")
				}
			}
		case secsurface.LeakCategoryTailscale:
			if strings.Contains(lower, leakSyntheticMarker) {
				continue
			}
			for _, m := range reTailscaleHost.FindAllStringSubmatch(line, -1) {
				if !allowedTSNetHosts[strings.ToLower(m[1])] {
					hits = append(hits, path+":"+lineNo+" (non_placeholder_ts_net)")
					break
				}
			}
			for _, m := range reTailscaleCGNA.FindAllStringSubmatch(line, -1) {
				if !strings.HasPrefix(m[1], "100.64.0.") {
					hits = append(hits, path+":"+lineNo+" (non_doc_tailscale_cgnat)")
					break
				}
			}
		case secsurface.LeakCategoryLocalPaths:
			if strings.Contains(lower, leakSyntheticMarker) {
				continue
			}
			for _, m := range reLocalUserPath.FindAllStringSubmatch(line, -1) {
				user := strings.ToLower(m[1])
				if !allowedLocalUsers[user] && strings.Trim(user, ".") != "" {
					hits = append(hits, path+":"+lineNo+" (local_user_path)")
					break
				}
			}
		}
	}
	return hits
}

func hasPlaceholder(lower string) bool {
	for _, p := range leakPlaceholders {
		if strings.Contains(lower, p) {
			return true
		}
	}
	return false
}
