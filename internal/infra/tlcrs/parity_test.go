package tlcrs

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/formalspec"
)

const (
	envRequired    = "UKAR_TLC_RS_REQUIRED"
	envParityHeavy = "UKAR_TLC_RS_PARITY_HEAVY"
	goldenPath     = "testdata/parity_golden.json"
)

// goldenCase is one result on a repo spec. Counts are checked for exit 0 only. The first
// cases are Java TLC 2.19 results. Java TLC is gone, so the SECSURF-ONTOLOGY cases are
// tlc-rs 0.2.1 results whose verdicts were checked by hand (CD-INSTALLER-TLC-RS).
type goldenCase struct {
	ID        string `json:"id"`
	Spec      string `json:"spec"`
	Cfg       string `json:"cfg"`
	Exit      int    `json:"exit"`
	Name      string `json:"name"`
	Generated int64  `json:"generated"`
	Distinct  int64  `json:"distinct"`
	Heavy     bool   `json:"heavy"`
}

var (
	violationRe = regexp.MustCompile(`(?m)^Error: (?:Invariant|Action property) (\S+) is violated(?:\.| by the initial state:)`)
	countsRe    = regexp.MustCompile(`(?m)^(\d+) states generated, (\d+) distinct states found`)
)

func loadGolden(t *testing.T) []goldenCase {
	t.Helper()
	raw, err := os.ReadFile(goldenPath)
	if err != nil {
		t.Fatalf("read golden file: %v", err)
	}
	var file struct {
		Cases []goldenCase `json:"cases"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatalf("decode golden file: %v", err)
	}
	return file.Cases
}

func findRepoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, statErr := os.Stat(filepath.Join(dir, "go.mod")); statErr == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("no go.mod above the test folder")
		}
		dir = parent
	}
}

func violationName(output string) string {
	if m := violationRe.FindStringSubmatch(output); m != nil {
		return m[1]
	}
	if strings.Contains(output, "Error: Deadlock reached.") {
		return "deadlock"
	}
	return ""
}

func stateCounts(t *testing.T, output string) (generated, distinct int64) {
	t.Helper()
	m := countsRe.FindStringSubmatch(output)
	if m == nil {
		t.Fatalf("no state counts in the output: %.300s", output)
	}
	generated, _ = strconv.ParseInt(m[1], 10, 64)
	distinct, _ = strconv.ParseInt(m[2], 10, 64)
	return generated, distinct
}

func listDir(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

// TestParity_GoldenCoversEveryCfgOfTheRepoSpecs needs no engine. A new cfg needs a golden entry.
func TestParity_GoldenCoversEveryCfgOfTheRepoSpecs(t *testing.T) {
	root := findRepoRoot(t)
	in := map[string]bool{}
	for _, c := range loadGolden(t) {
		in[c.Cfg] = true
	}
	specs, _ := filepath.Glob(filepath.Join(root, "obsidian-vault", "13-Formal-Specs", "*", "spec.tla"))
	if len(specs) == 0 {
		t.Fatal("no repo spec found: the golden test would check nothing")
	}
	for _, spec := range specs {
		cfgs, _ := filepath.Glob(filepath.Join(filepath.Dir(spec), "*.cfg"))
		for _, cfg := range cfgs {
			rel, _ := filepath.Rel(root, cfg)
			if !in[filepath.ToSlash(rel)] {
				t.Errorf("%s has no golden entry: run an accepted tlc-rs release on it, check the verdict by hand, and add the result", rel)
			}
		}
	}
}

// TestParity_RepoSpecsMatchTheJavaGolden runs tlc-rs on the repo specs. Heavy cases need UKAR_TLC_RS_PARITY_HEAVY=1.
func TestParity_RepoSpecsMatchTheJavaGolden(t *testing.T) {
	r := NewRunner(os.Getenv(EnvBin))
	if _, err := r.Engine(); err != nil {
		if os.Getenv(envRequired) == "1" {
			t.Fatalf("tlc-rs is required: %v", err)
		}
		t.Skipf("tlc-rs is not available: %v", err)
	}
	root := findRepoRoot(t)
	for _, c := range loadGolden(t) {
		t.Run(c.ID, func(t *testing.T) {
			timeout := 3 * time.Minute
			if c.Heavy {
				if os.Getenv(envParityHeavy) != "1" {
					t.Skip("heavy case: set " + envParityHeavy + "=1")
				}
				timeout = 40 * time.Minute
			}
			spec := filepath.Join(root, c.Spec)
			before := listDir(t, filepath.Dir(spec))
			res, err := r.Check(context.Background(), formalspec.CheckRequest{SpecPath: spec, ConfigPath: filepath.Join(root, c.Cfg), Timeout: timeout})
			if err != nil {
				t.Fatalf("Check: %v", err)
			}
			if res.ExitCode != c.Exit || res.Class != formalspec.ClassifyExit(c.Exit) {
				t.Fatalf("exit = %d (%s), want %d: %.400s", res.ExitCode, res.Class, c.Exit, res.Output)
			}
			if got := violationName(res.Output); got != c.Name {
				t.Errorf("violated name = %q, want %q", got, c.Name)
			}
			if c.Exit == 0 {
				generated, distinct := stateCounts(t, res.Output)
				if !res.Valid || generated != c.Generated || distinct != c.Distinct {
					t.Errorf("valid = %v generated = %d distinct = %d, want true %d %d", res.Valid, generated, distinct, c.Generated, c.Distinct)
				}
			}
			if after := listDir(t, filepath.Dir(spec)); !reflect.DeepEqual(before, after) {
				t.Errorf("the run changed the spec folder: %v -> %v", before, after)
			}
		})
	}
}
