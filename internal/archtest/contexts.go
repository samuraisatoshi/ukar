package archtest

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// LayerRoots are the folders whose direct children are the bounded contexts (CD-ARCH-CONFORMANCE-ARCHTEST).
var LayerRoots = []string{"internal/domain", "internal/app", "internal/infra"}

// DiscoverContexts returns the sorted names of the direct child folders of the layer roots that hold a Go
// file. A name in more than one root is one context. A testdata folder is never read. An empty result is an
// error, so a moved root cannot make the suite pass with nothing to check.
func DiscoverContexts(root string) ([]string, error) {
	names := map[string]bool{}
	for _, lr := range LayerRoots {
		entries, err := os.ReadDir(filepath.Join(root, filepath.FromSlash(lr)))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("archtest: read %s: %w", lr, err)
		}
		for _, e := range entries {
			if !e.IsDir() || e.Name() == "testdata" {
				continue
			}
			has, err := holdsGo(filepath.Join(root, filepath.FromSlash(lr), e.Name()))
			if err != nil {
				return nil, err
			}
			if has {
				names[e.Name()] = true
			}
		}
	}
	if len(names) == 0 {
		return nil, fmt.Errorf("archtest: no bounded context under %s in %s", strings.Join(LayerRoots, ", "), root)
	}
	return sortedKeys(names), nil
}

var errFound = errors.New("found")

// holdsGo reports whether dir or a sub-folder that is not testdata holds a .go file.
func holdsGo(dir string) (bool, error) {
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() == "testdata" {
			return filepath.SkipDir
		}
		if !d.IsDir() && strings.HasSuffix(d.Name(), ".go") {
			return errFound
		}
		return nil
	})
	if errors.Is(err, errFound) {
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("archtest: walk %s: %w", dir, err)
	}
	return false, nil
}

// Inventory is the committed list of the expected folder names. A context gets the layer rules. A technical
// package is shared code that belongs to no context, so the suite does not apply the context rules to it.
type Inventory struct {
	Contexts  []string
	Technical []string
}

// ReadInventory parses lines "context <name>" and "technical <name> <reason>". A blank line or a line that
// starts with # is skipped. A duplicate name, an unknown kind or a technical line with no reason is an error.
func ReadInventory(path string) (Inventory, error) {
	f, err := os.Open(path)
	if err != nil {
		return Inventory{}, fmt.Errorf("archtest: open inventory: %w", err)
	}
	defer f.Close()
	var inv Inventory
	seen := map[string]int{}
	sc := bufio.NewScanner(f)
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			return Inventory{}, fmt.Errorf("archtest: inventory line %d: want a kind and a name: %q", n, line)
		}
		kind, name := fields[0], fields[1]
		if prev, dup := seen[name]; dup {
			return Inventory{}, fmt.Errorf("archtest: inventory line %d: %s is also on line %d", n, name, prev)
		}
		seen[name] = n
		switch {
		case kind == "context":
			inv.Contexts = append(inv.Contexts, name)
		case kind == "technical" && len(fields) > 2:
			inv.Technical = append(inv.Technical, name)
		case kind == "technical":
			return Inventory{}, fmt.Errorf("archtest: inventory line %d: technical %s needs a reason", n, name)
		default:
			return Inventory{}, fmt.Errorf("archtest: inventory line %d: unknown kind %q", n, kind)
		}
	}
	if err := sc.Err(); err != nil {
		return Inventory{}, fmt.Errorf("archtest: read inventory: %w", err)
	}
	sort.Strings(inv.Contexts)
	sort.Strings(inv.Technical)
	return inv, nil
}

// Drift compares the discovered names with the inventory. missing are discovered names that the inventory
// does not list. stale are inventory names that have no folder.
func (inv Inventory) Drift(discovered []string) (missing, stale []string) {
	listed := map[string]bool{}
	for _, n := range append(append([]string{}, inv.Contexts...), inv.Technical...) {
		listed[n] = true
	}
	found := map[string]bool{}
	for _, n := range discovered {
		found[n] = true
		if !listed[n] {
			missing = append(missing, n)
		}
	}
	for _, n := range sortedKeys(listed) {
		if !found[n] {
			stale = append(stale, n)
		}
	}
	return missing, stale
}

// RulesFor returns the layer rules of one context. A context with its own rule set keeps it. Any other
// context gets the generic rules. technical is the inventory list of technical packages:
//
//	R1 the domain imports only the standard library, its own domain and the shared kernel.
//	R2 the application imports only the standard library, its own domain and application, and the shared kernel.
//	R3 the domain, the application and an adapter do not import another infrastructure package.
//	R4 they do not import another context.
//	R5 no file has more than MaxFileLines lines.
//	R6 an adapter may also import third-party packages, its own application and adapter, and infra helpers.
//	R7 the HTTP adapter imports only the standard library, its own domain and application, the kernel and httputil.
//
// The shared kernel is a technical package of internal/domain. An infra helper is one of internal/infra.
func RulesFor(module, ctx string, technical []string) []Rule {
	switch ctx {
	case "docsummary":
		return DocSummaryRules(module)
	case "memoryindex":
		return MemoryIndexRules(module)
	case "agentrules":
		return AgentRulesRules(module)
	}
	var kernel, helpers []string
	for _, n := range technical {
		kernel = append(kernel, module+"/internal/domain/"+n)
		helpers = append(helpers, module+"/internal/infra/"+n)
	}
	with := func(base []string, extra ...[]string) []string {
		out := append([]string{}, base...)
		for _, e := range extra {
			out = append(out, e...)
		}
		return out
	}
	domain, app, infra := module+"/internal/domain/"+ctx, module+"/internal/app/"+ctx, module+"/internal/infra/"+ctx
	httpDir := "internal/infra/httpapi/" + ctx
	return []Rule{
		{Name: "R1", Dir: "internal/domain/" + ctx, AllowedInternal: with([]string{domain}, kernel)},
		{Name: "R2", Dir: "internal/app/" + ctx, AllowedInternal: with([]string{domain, app}, kernel)},
		{Name: "R6", Dir: "internal/infra/" + ctx, AllowThirdParty: true,
			AllowedInternal: with([]string{domain, app, infra}, kernel, helpers)},
		{Name: "R7", Dir: httpDir, AllowedInternal: with([]string{
			domain, app, module + "/" + httpDir, module + "/internal/infra/httputil",
		}, kernel)},
	}
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
