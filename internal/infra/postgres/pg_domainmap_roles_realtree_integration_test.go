//go:build integration

package postgres_test

import (
	"context"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	dmapp "github.com/samuraisatoshi/ukar/internal/app/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"github.com/samuraisatoshi/ukar/internal/infra/extractor"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

// TestDomainMapRolesOnARealTree runs the role step on a real tree in a throwaway DB. It logs counts only.
// Opt in: UKAR_ROLES_REAL_GO_ROOT and UKAR_ROLES_REAL_TS_ROOT name the roots (CD-DOMAINMAP-SECURITY-ROLES).
func TestDomainMapRolesOnARealTree(t *testing.T) {
	goRoot, tsRoot := os.Getenv("UKAR_ROLES_REAL_GO_ROOT"), os.Getenv("UKAR_ROLES_REAL_TS_ROOT")
	if goRoot == "" && tsRoot == "" {
		t.Skip("set UKAR_ROLES_REAL_GO_ROOT or UKAR_ROLES_REAL_TS_ROOT to run the real tree check")
	}
	pool, _, _ := dmBoot(t)
	ctx := context.Background()
	rules, err := dmapp.DefaultSecRoleRules()
	if err != nil {
		t.Fatalf("rules: %v", err)
	}
	store := postgres.NewPgEntityRoleStore(pool)
	uow := postgres.NewPgUnitOfWork(pool)
	runs := []struct {
		root, lang string
		mode       domainmap.ExtractMode
		ex         domainmap.Extractor
	}{
		{goRoot, "go", domainmap.ExtractModeTypeCheck, extractor.NewGoExtractor()},
		{goRoot, "go", domainmap.ExtractModeSyntax, extractor.NewGoExtractor()},
		{tsRoot, "typescript", domainmap.ExtractModeSyntax, extractor.NewTSTSExtractor()},
	}
	for i, r := range runs {
		if r.root == "" {
			continue
		}
		opts := domainmap.ExtractOptions{Root: r.root, Language: r.lang, Mode: r.mode}
		plain := dmapp.NewAnalyzeService(r.ex, uow, dmapp.Config{})
		roles := dmapp.NewAnalyzeService(r.ex, uow, dmapp.Config{RoleTagger: extractor.NewFileSecRoleTagger(rules), RoleStore: store})
		opts.WorkspaceID = "ws-real-plain-" + string(rune('a'+i))
		start := time.Now()
		if _, err := plain.Analyze(ctx, opts); err != nil {
			t.Fatalf("%s %s plain: %v", r.lang, r.mode, err)
		}
		plainTime := time.Since(start)
		opts.WorkspaceID = "ws-real-roles-" + string(rune('a'+i))
		start = time.Now()
		if _, err := roles.Analyze(ctx, opts); err != nil {
			t.Fatalf("%s %s with roles: %v", r.lang, r.mode, err)
		}
		t.Logf("%s %s: analyze %v without roles, %v with roles", r.lang, r.mode, plainTime.Round(time.Millisecond), time.Since(start).Round(time.Millisecond))
		cov, err := store.ScopeRoleCoverage(ctx, opts.WorkspaceID)
		if err != nil {
			t.Fatalf("coverage: %v", err)
		}
		for _, c := range cov {
			t.Logf("  coverage: unplaced %d, no span %d, large %d, outside root %d, unreadable %d",
				c.UnplacedMatches, c.NoSpanEntities, c.LargeFiles, c.OutsideRootFiles, c.UnreadableFiles)
		}
		perRule := map[string]int{}
		for _, row := range roleRows(t, pool, opts.WorkspaceID) {
			perRule[row[strings.LastIndex(row, "|")+1:]]++
		}
		keys := make([]string, 0, len(perRule))
		for k := range perRule {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			t.Logf("  %s: %d", k, perRule[k])
		}
	}
}
