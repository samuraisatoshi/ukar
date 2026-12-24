package archtest

import (
	"bufio"
	"fmt"
	"os"
	"sort"
	"strings"
)

// Key is the identity of a violation in the baseline: rule, file and imported path, with no line number,
// so an edit above an import does not change it. A file rule has "-" as its imported path.
func (v Violation) Key() string {
	imp := v.Import
	if imp == "" {
		imp = "-"
	}
	return v.Rule + " " + v.File + " " + imp
}

// CheckContexts applies RulesFor to each context of the inventory and returns the sorted violation keys.
func CheckContexts(root, module string, inv Inventory) ([]string, error) {
	var keys []string
	for _, ctx := range inv.Contexts {
		vs, err := CheckLayers(root, RulesFor(module, ctx, inv.Technical))
		if err != nil {
			return nil, fmt.Errorf("archtest: context %s: %w", ctx, err)
		}
		for _, v := range vs {
			keys = append(keys, v.Key())
		}
	}
	sort.Strings(keys)
	return keys, nil
}

// CompareBaseline compares the found keys and the baseline keys as multisets. added are found keys with no
// baseline entry left; stale are baseline entries with no found key left.
func CompareBaseline(found, baseline []string) (added, stale []string) {
	left := map[string]int{}
	for _, k := range baseline {
		left[k]++
	}
	for _, k := range found {
		if left[k] > 0 {
			left[k]--
			continue
		}
		added = append(added, k)
	}
	for _, k := range baseline {
		if left[k] > 0 {
			left[k]--
			stale = append(stale, k)
		}
	}
	sort.Strings(added)
	sort.Strings(stale)
	return added, stale
}

// ReadBaseline reads one key for each line. A blank line or a line that starts with # is skipped.
func ReadBaseline(path string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("archtest: open baseline: %w", err)
	}
	defer f.Close()
	var keys []string
	sc := bufio.NewScanner(f)
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if len(strings.Fields(line)) != 3 {
			return nil, fmt.Errorf("archtest: baseline line %d: want rule, file and import: %q", n, line)
		}
		keys = append(keys, line)
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("archtest: read baseline: %w", err)
	}
	return keys, nil
}

// baselineHeader starts the baseline file. The file holds only accepted debt: it may only shrink.
const baselineHeader = `# Accepted layer violations of every bounded context (CD-ARCH-CONFORMANCE-ARCHTEST).
# One line: rule, file, imported path ("-" for a file rule). go test fails on a new violation and on a stale line.
# Fix code to remove a line. Regenerate with: go test ./internal/archtest/ -run TestBaseline -update-baseline
`

// WriteBaseline writes the header and the sorted keys.
func WriteBaseline(path string, keys []string) error {
	var b strings.Builder
	b.WriteString(baselineHeader)
	sorted := append([]string(nil), keys...)
	sort.Strings(sorted)
	for _, k := range sorted {
		b.WriteString(k + "\n")
	}
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		return fmt.Errorf("archtest: write baseline: %w", err)
	}
	return nil
}
