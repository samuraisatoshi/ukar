package main

import (
	"bufio"
	"context"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	ontoapp "github.com/samuraisatoshi/ukar/internal/app/ontology"
	ontodomain "github.com/samuraisatoshi/ukar/internal/domain/ontology"
)

var (
	adrSectionRE = regexp.MustCompile(`^#{2,3}\s+(ADR-\d+[A-Za-z0-9-]*)\s*[—–:\-]?\s*(.*)$`)
	adrSlugRE    = regexp.MustCompile(`[^A-Za-z0-9_-]+`)
)

func (a *ontologySprint6Adapter) resolveWorkspaceRoot(ctx context.Context, ws string) string {
	if a.wsRepo == nil {
		return ""
	}
	w, err := a.wsRepo.FindByID(ctx, ws)
	if err != nil || w == nil {
		return ""
	}
	if root := strings.TrimSpace(w.GitRoot); root != "" {
		return root
	}
	return strings.TrimSpace(w.Directory)
}

func (a *ontologySprint6Adapter) ListVaultADRs(ctx context.Context, ws string) ([]ontoapp.BootstrapItem, error) {
	root := a.resolveWorkspaceRoot(ctx, ws)
	if root == "" {
		return nil, nil
	}
	return scanADRs(root), nil
}

func (a *ontologySprint6Adapter) ListFormalSpecs(ctx context.Context, ws string) ([]ontoapp.BootstrapItem, error) {
	root := a.resolveWorkspaceRoot(ctx, ws)
	if root == "" {
		return nil, nil
	}
	return scanFormalSpecs(root), nil
}

func scanADRs(root string) []ontoapp.BootstrapItem {
	seen := make(map[string]struct{})
	var out []ontoapp.BootstrapItem

	addItem := func(item ontoapp.BootstrapItem) {
		if item.ID == "" || item.Title == "" {
			return
		}
		if _, dup := seen[item.ID]; dup {
			return
		}
		seen[item.ID] = struct{}{}
		out = append(out, item)
	}

	// 1. Parse ADR headings inside docs/Decisions.md (common monorepo format).
	decisionsPath := filepath.Join(root, "docs", "Decisions.md")
	if data, err := os.ReadFile(decisionsPath); err == nil {
		rel := "docs/Decisions.md"
		for _, it := range parseADRMarkdown(string(data), rel) {
			addItem(it)
		}
	}

	// 2. Walk standalone ADR markdown files under docs/adr, docs/adrs, and obsidian-vault.
	for _, relDir := range []string{"docs/adr", "docs/adrs", "obsidian-vault"} {
		dir := filepath.Join(root, relDir)
		info, err := os.Stat(dir)
		if err != nil || !info.IsDir() {
			continue
		}
		_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, werr error) error {
			if werr != nil {
				return nil
			}
			if d.IsDir() {
				if skipScanDir(d.Name()) {
					return filepath.SkipDir
				}
				return nil
			}
			name := d.Name()
			if !strings.HasSuffix(strings.ToLower(name), ".md") {
				return nil
			}
			if relDir == "obsidian-vault" && !strings.Contains(strings.ToUpper(name), "ADR") {
				return nil
			}
			rel, rerr := filepath.Rel(root, p)
			if rerr != nil {
				return nil
			}
			rel = filepath.ToSlash(rel)
			id := cleanDocID(strings.TrimSuffix(name, filepath.Ext(name)))
			title, desc := readMarkdownTitleSummary(p, id)
			addItem(ontoapp.BootstrapItem{
				ID:          id,
				Title:       title,
				Description: desc,
				Status:      ontodomain.StatusImplemented,
				Metadata:    map[string]string{"file": rel},
			})
			return nil
		})
	}
	return out
}

func parseADRMarkdown(content, relPath string) []ontoapp.BootstrapItem {
	var out []ontoapp.BootstrapItem
	var curID, curTitle string
	var descLines []string

	flush := func() {
		if curID == "" {
			return
		}
		title := strings.TrimSpace(curTitle)
		if title == "" {
			title = curID
		}
		st := ontodomain.StatusImplemented
		if strings.Contains(strings.ToLower(title), "superseded") {
			st = ontodomain.StatusDeprecated
		}
		desc := truncateUTF8Safe(strings.TrimSpace(strings.Join(descLines, " ")), 280)
		out = append(out, ontoapp.BootstrapItem{
			ID:          curID,
			Title:       curID + ": " + title,
			Description: desc,
			Status:      st,
			Metadata:    map[string]string{"file": relPath},
		})
		curID, curTitle = "", ""
		descLines = nil
	}

	sc := bufio.NewScanner(strings.NewReader(content))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if m := adrSectionRE.FindStringSubmatch(line); m != nil {
			flush()
			curID = m[1]
			curTitle = strings.TrimSpace(m[2])
			continue
		}
		if curID != "" && line != "" && !strings.HasPrefix(line, "#") && len(descLines) < 3 {
			descLines = append(descLines, line)
		}
	}
	flush()
	return out
}

func scanFormalSpecs(root string) []ontoapp.BootstrapItem {
	seen := make(map[string]struct{})
	var out []ontoapp.BootstrapItem

	for _, relDir := range []string{"spec", "specs", "formal", filepath.Join("obsidian-vault", "13-Formal-Specs")} {
		dir := filepath.Join(root, relDir)
		info, err := os.Stat(dir)
		if err != nil || !info.IsDir() {
			continue
		}
		_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, werr error) error {
			if werr != nil {
				return nil
			}
			if d.IsDir() {
				if skipScanDir(d.Name()) || d.Name() == "states" {
					return filepath.SkipDir
				}
				return nil
			}
			name := d.Name()
			lower := strings.ToLower(name)
			if strings.Contains(name, "_TTrace_") {
				return nil
			}
			if !strings.HasSuffix(lower, ".spock") && !strings.HasSuffix(lower, ".tla") {
				return nil
			}
			rel, rerr := filepath.Rel(root, p)
			if rerr != nil {
				return nil
			}
			rel = filepath.ToSlash(rel)
			id := cleanDocID(strings.TrimSuffix(rel, filepath.Ext(rel)))
			if _, dup := seen[id]; dup {
				return nil
			}
			seen[id] = struct{}{}
			title, desc := readSpecTitleSummary(p, strings.TrimSuffix(name, filepath.Ext(name)))
			out = append(out, ontoapp.BootstrapItem{
				ID:          id,
				Title:       title,
				Description: desc,
				Status:      ontodomain.StatusImplemented,
				Metadata:    map[string]string{"file": rel},
			})
			return nil
		})
	}
	return out
}

func (a *ontologySprint6Adapter) ListDomainMapModules(ctx context.Context, ws string) ([]ontoapp.DomainMapModule, error) {
	if a.pool == nil {
		return nil, nil
	}
	roots := resolveWorkspaceRoots(ctx, a.wsRepo, ws)
	rows, err := a.pool.Query(ctx, `
		SELECT fqn, kind, COALESCE(file,'')
		FROM dm_entities
		WHERE workspace_id = $1 AND COALESCE(file,'') <> ''
		ORDER BY fqn
		LIMIT 20000`, ws)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	type agg struct {
		count int
		fqns  []string
	}
	byMod := make(map[string]*agg)
	for rows.Next() {
		var fqn, kind, file string
		if rows.Scan(&fqn, &kind, &file) != nil {
			continue
		}
		rel := normalizeWorkspaceRelPathAny(roots, file)
		if rel == "" || isTestFile(rel) {
			continue
		}
		mod := deriveModuleKey(rel)
		if mod == "" {
			continue
		}
		g := byMod[mod]
		if g == nil {
			g = &agg{}
			byMod[mod] = g
		}
		g.count++
		if len(g.fqns) < 5 && isRepresentativeKind(kind) {
			g.fqns = append(g.fqns, fqn)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	mods := make([]ontoapp.DomainMapModule, 0, len(byMod))
	for key, g := range byMod {
		mods = append(mods, ontoapp.DomainMapModule{
			ModuleKey:     key,
			Label:         key,
			TopEntityFQNs: g.fqns,
			EntityCount:   g.count,
		})
	}
	sort.Slice(mods, func(i, j int) bool {
		if mods[i].EntityCount != mods[j].EntityCount {
			return mods[i].EntityCount > mods[j].EntityCount
		}
		return mods[i].ModuleKey < mods[j].ModuleKey
	})
	if len(mods) > 40 {
		mods = mods[:40]
	}
	return mods, nil
}

func (a *ontologySprint6Adapter) ListSecurityRoleBindings(ctx context.Context, ws string) ([]ontoapp.DomainMapRoleBinding, error) {
	if a.pool == nil {
		return nil, nil
	}
	rows, err := a.pool.Query(ctx, `
		SELECT role, rule_id, fqn, file, line
		FROM (
			SELECT r.role, r.rule_id, r.fqn, COALESCE(e.file,'') AS file, r.line,
			       ROW_NUMBER() OVER (PARTITION BY r.role ORDER BY r.fqn) AS rn
			FROM dm_entity_roles r
			LEFT JOIN dm_entities e ON e.workspace_id = r.workspace_id AND e.fqn = r.fqn
			WHERE r.workspace_id = $1 AND r.role IN ('http_handler','db_access','secret_read')
		) ranked
		WHERE rn <= 15
		ORDER BY role, fqn`, ws)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	roots := resolveWorkspaceRoots(ctx, a.wsRepo, ws)
	var out []ontoapp.DomainMapRoleBinding
	for rows.Next() {
		var rb ontoapp.DomainMapRoleBinding
		if rows.Scan(&rb.Role, &rb.RuleID, &rb.EntityFQN, &rb.File, &rb.Line) == nil {
			rb.File = normalizeWorkspaceRelPathAny(roots, rb.File)
			out = append(out, rb)
		}
	}
	return out, rows.Err()
}

func (a *ontologySprint6Adapter) ListEpicCardLinks(ctx context.Context, ws string) ([]ontoapp.EpicCardLink, error) {
	if a.pool == nil {
		return nil, nil
	}
	rows, err := a.pool.Query(ctx, `SELECT epic_id, id FROM kb_cards WHERE workspace_id = $1 AND COALESCE(epic_id,'') <> '' LIMIT 500`, ws)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ontoapp.EpicCardLink
	for rows.Next() {
		var l ontoapp.EpicCardLink
		if rows.Scan(&l.EpicID, &l.CardID) == nil {
			out = append(out, l)
		}
	}
	return out, rows.Err()
}

func deriveModuleKey(file string) string {
	rel := normalizeWorkspaceRelPath("", file)
	if rel == "" {
		return ""
	}
	dir := path.Dir(rel)
	if dir == "." || dir == "" {
		return ""
	}
	parts := strings.Split(dir, "/")
	if len(parts) >= 3 && (parts[0] == "internal" || parts[0] == "cmd" || parts[0] == "pkg") {
		return strings.Join(parts[:3], "/")
	}
	if len(parts) >= 2 {
		return strings.Join(parts[:2], "/")
	}
	return parts[0]
}

func isTestFile(file string) bool {
	l := strings.ToLower(file)
	for _, s := range []string{"_test.go", ".test.ts", ".spec.ts", ".test.tsx", ".spec.tsx", "_test.py", "_test.rs"} {
		if strings.HasSuffix(l, s) {
			return true
		}
	}
	return false
}

func isRepresentativeKind(kind string) bool {
	switch strings.ToLower(kind) {
	case "struct", "interface", "class", "type", "func", "function", "service", "method":
		return true
	default:
		return kind != ""
	}
}

func skipScanDir(name string) bool {
	switch name {
	case ".git", "node_modules", "dist", "vendor", ".lake", "target":
		return true
	default:
		return false
	}
}

func cleanDocID(raw string) string {
	s := adrSlugRE.ReplaceAllString(strings.ToUpper(strings.TrimSpace(raw)), "-")
	return strings.Trim(s, "-")
}

func readMarkdownTitleSummary(path, fallback string) (string, string) {
	f, err := os.Open(path)
	if err != nil {
		return fallback, ""
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	title := ""
	var lines []string
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		if title == "" && strings.HasPrefix(line, "#") {
			title = strings.TrimSpace(strings.TrimLeft(line, "#"))
			continue
		}
		if !strings.HasPrefix(line, "#") && len(lines) < 2 {
			lines = append(lines, line)
		}
		if title != "" && len(lines) >= 2 {
			break
		}
	}
	if title == "" {
		title = fallback
	}
	desc := truncateUTF8Safe(strings.Join(lines, " "), 240)
	return title, desc
}

func readSpecTitleSummary(path, fallback string) (string, string) {
	f, err := os.Open(path)
	if err != nil {
		return fallback, ""
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	var comments []string
	for i := 0; i < 12 && sc.Scan(); i++ {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "//") {
			comments = append(comments, strings.TrimSpace(strings.TrimPrefix(line, "//")))
		} else if strings.HasPrefix(line, `\*`) {
			comments = append(comments, strings.TrimSpace(strings.TrimPrefix(line, `\*`)))
		}
	}
	desc := truncateUTF8Safe(strings.Join(comments, " "), 260)
	return "Spec: " + fallback, desc
}

func truncateUTF8Safe(s string, maxBytes int) string {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s
	}
	limit := maxBytes
	for limit > 0 && !utf8.RuneStart(s[limit]) {
		limit--
	}
	return s[:limit]
}
