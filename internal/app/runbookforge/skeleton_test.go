package runbookforgeapp

import (
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/runbookforge"
)

const scannerTmpl = "python3 - <<'EOF'\nHOST=%s\nscan(HOST)\nprobe(HOST)\nEOF"

func hashOf(cmd string) string { return runbookforge.OpSignatureHash(Normalize(cmd)) }

// Guards the core decision: the same op re-run against a different target must
// dedup to one signature (IP, and hostname via the host= assignment rule).
func TestNormalize_SameOpDifferentTarget_SameHash(t *testing.T) {
	a := strings.Replace(scannerTmpl, "%s", "'198.51.100.72'", 1)
	b := strings.Replace(scannerTmpl, "%s", "'10.0.0.5'", 1)
	c := strings.Replace(scannerTmpl, "%s", "'example.com'", 1)
	if hashOf(a) != hashOf(b) {
		t.Errorf("same scanner, different IP must share a signature:\n a=%q\n b=%q", Normalize(a), Normalize(b))
	}
	if hashOf(a) != hashOf(c) {
		t.Errorf("same scanner, IP vs hostname must share a signature:\n a=%q\n c=%q", Normalize(a), Normalize(c))
	}
}

// Regression guard against the commandSkeleton failure mode: two DIFFERENT
// programs with equal-length bodies must NOT collapse to the same signature.
func TestNormalize_DifferentProgramsEqualLength_DifferentHash(t *testing.T) {
	x := "python3 - <<'EOF'\naaaa.connect(bb)\nmore(code)\nEOF"
	y := "python3 - <<'EOF'\ncc.readfile(ddd)\nmore(code)\nEOF"
	if len("aaaa.connect(bb)") != len("cc.readfile(ddd)") {
		t.Fatalf("test bodies must be equal length to exercise the guard")
	}
	if hashOf(x) == hashOf(y) {
		t.Errorf("different programs must not share a signature: %q", Normalize(x))
	}
}

// Enforces the secret-free invariant in code, not just in a doc comment.
func TestNormalize_SecretFree(t *testing.T) {
	cmd := "python3 - <<'EOF'\nTOKEN='sk-test-abc123def456ghi789'\nuse(TOKEN)\nmore()\nEOF"
	skel := Normalize(cmd)
	sample := sampleFromSkeleton(skel)
	for _, leak := range []string{"sk-test", "abc123def456", "ghi789"} {
		if strings.Contains(skel, leak) {
			t.Errorf("skeleton leaks secret %q: %q", leak, skel)
		}
		if strings.Contains(sample, leak) {
			t.Errorf("sample leaks secret %q: %q", leak, sample)
		}
	}
	// Code identity is still preserved.
	if !strings.Contains(skel, "use") || !strings.Contains(strings.ToLower(skel), "token") {
		t.Errorf("skeleton must keep code identity, got %q", skel)
	}
}

func TestIsSubstantialInlineOp(t *testing.T) {
	cases := []struct {
		name string
		cmd  string
		want bool
	}{
		{"multiline python heredoc", "python3 - <<'EOF'\nimport os\nos.stat('x')\nEOF", true},
		{"short heredoc under 4 lines", "python3 - <<'EOF'\npass\nEOF", false},
		{"inline -c multi statement", "python3 -c 'import os; os.system(z); print(1)'", true},
		{"inline -c single statement", "python3 -c 'print(1)'", false},
		{"git status", "git status", false},
		{"ls", "ls -la", false},
		{"go test", "go test ./...", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsSubstantialInlineOp(tc.cmd); got != tc.want {
				t.Errorf("IsSubstantialInlineOp(%q) = %v, want %v", tc.cmd, got, tc.want)
			}
		})
	}
}
