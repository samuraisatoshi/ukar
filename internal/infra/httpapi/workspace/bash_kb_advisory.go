package wshttp

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
)

// KBAdvisoryPort is the scored-search port for bash pre-execution KB lookup.
type KBAdvisoryPort interface {
	SearchScored(ctx context.Context, workspaceID, query string, k int) ([]KBAdvisoryHit, error)
}

// KBAdvisoryHit is a single scored KB entry returned by KBAdvisoryPort.
type KBAdvisoryHit struct {
	Problem  string
	Solution string
	Score    float32
}

var (
	operationalRE = regexp.MustCompile(`\b(deploy|migrate|build|install|run|psql|docker|make|npm|go\s+build|go\s+test|go\s+run)\b`)
	trivialRE     = regexp.MustCompile(`^(ls|cat|echo|pwd|cd|grep|find|head|tail|wc|sort|which|type|env|export|unset)\b`)
)

func kbBashThreshold() float32 {
	if s := os.Getenv("KB_BASH_THRESHOLD"); s != "" {
		if f, err := strconv.ParseFloat(s, 32); err == nil {
			return float32(f)
		}
	}
	return 0.72
}

// shouldSearchKB returns true when the command warrants a KB advisory lookup:
// non-trivial length, not a read-only shell built-in, and contains an
// operational keyword that signals mutating or infra-touching work.
func shouldSearchKB(cmd string) bool {
	cmd = strings.TrimSpace(cmd)
	if len(cmd) <= 25 {
		return false
	}
	if trivialRE.MatchString(cmd) {
		return false
	}
	return operationalRE.MatchString(cmd)
}

// buildKBAdvisory queries KB and returns a "## KB Advisory\n…\n\n" block when
// hits above threshold are found. Returns "" on no hits, threshold miss,
// nil port, or any error (fail-open — never blocks execution).
func buildKBAdvisory(ctx context.Context, port KBAdvisoryPort, workspaceID, cmd string) string {
	if port == nil || workspaceID == "" || !shouldSearchKB(cmd) {
		return ""
	}
	threshold := kbBashThreshold()
	hits, err := port.SearchScored(ctx, workspaceID, cmd, 3)
	if err != nil || len(hits) == 0 {
		return ""
	}
	var lines []string
	for _, h := range hits {
		if h.Score < threshold {
			continue
		}
		excerpt := h.Solution
		if len(excerpt) > 200 {
			excerpt = excerpt[:197] + "…"
		}
		lines = append(lines, fmt.Sprintf("- **%s**: %s", h.Problem, excerpt))
	}
	if len(lines) == 0 {
		return ""
	}
	return "## KB Advisory\n" + strings.Join(lines, "\n") + "\n\n"
}
