package main

import (
	"context"
	"fmt"
	"log/slog"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	dmapp "github.com/samuraisatoshi/ukar/internal/app/domainmap"
	kbapp "github.com/samuraisatoshi/ukar/internal/app/kanban"
	ontoapp "github.com/samuraisatoshi/ukar/internal/app/ontology"
	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	ontodomain "github.com/samuraisatoshi/ukar/internal/domain/ontology"
)

const maxScopeMatchedEntities = 200

var (
	rePathHint     = regexp.MustCompile(`(?i)\b(?:internal|cmd|spec|docs|ukar-mcp|ukar-web|scripts)/[a-z0-9._/-]+`)
	highRiskTokens = []string{"spec/", "fsm", "isolation", "auth", "security", "secret", "tenant", "boundary", "rbac"}
)

type ontologyWorkflowAdapter struct {
	pool           *pgxpool.Pool
	wsRepo         workspaceRootReader
	entities       domainmap.EntityReader
	dmOnto         *dmOntologyAdapter
	conformanceSvc *dmapp.ConformanceService
	ontoSvc        *ontoapp.Service
}

func newOntologyWorkflowAdapter(
	pool *pgxpool.Pool,
	wsRepo workspaceRootReader,
	entities domainmap.EntityReader,
	dmOnto *dmOntologyAdapter,
	conformanceSvc *dmapp.ConformanceService,
	ontoSvc *ontoapp.Service,
) *ontologyWorkflowAdapter {
	if dmOnto == nil && ontoSvc == nil && conformanceSvc == nil {
		return nil
	}
	return &ontologyWorkflowAdapter{
		pool:           pool,
		wsRepo:         wsRepo,
		entities:       entities,
		dmOnto:         dmOnto,
		conformanceSvc: conformanceSvc,
		ontoSvc:        ontoSvc,
	}
}

func (a *ontologyWorkflowAdapter) AnalyzeScopeImpact(ctx context.Context, ws string, card kanban.Card) (kbapp.DerivedOntologyImpact, error) {
	if a == nil || ws == "" {
		return kbapp.DerivedOntologyImpact{}, nil
	}
	hints := extractScopePathHints(card)
	impact := kbapp.DerivedOntologyImpact{
		HighRisk: containsHighRiskHint(card.ScopeDoc + " " + card.Title + " " + card.Description),
	}
	if len(hints) == 0 || a.entities == nil || a.dmOnto == nil {
		return impact, nil
	}
	roots := resolveWorkspaceRoots(ctx, a.wsRepo, ws)
	fqns := a.matchEntityFQNs(ctx, ws, roots, hints, maxScopeMatchedEntities)
	if len(fqns) == 0 {
		return impact, nil
	}
	bi, err := a.dmOnto.ResolveBusinessImpact(ctx, ws, fqns)
	if err != nil {
		return impact, fmt.Errorf("resolve scope business impact: %w", err)
	}
	if bi != nil {
		populateImpactRefs(&impact, bi)
	}
	if !impact.HighRisk && a.hasCriticalSecurityRole(ctx, ws, fqns) {
		impact.HighRisk = true
	}
	return impact, nil
}

func (a *ontologyWorkflowAdapter) AnalyzeDiffGate(ctx context.Context, ws string, _ kanban.Card) (kbapp.DerivedOntologyImpact, error) {
	if a == nil || ws == "" || a.wsRepo == nil {
		return kbapp.DerivedOntologyImpact{}, nil
	}
	roots := resolveWorkspaceRoots(ctx, a.wsRepo, ws)
	if len(roots) == 0 {
		return kbapp.DerivedOntologyImpact{}, nil
	}
	changed := collectGitChangedFilesAcrossRoots(ctx, roots)
	if len(changed) == 0 {
		return kbapp.DerivedOntologyImpact{}, nil
	}
	var impact kbapp.DerivedOntologyImpact
	var fqns []string
	if a.entities != nil {
		// No arbitrary entity cap for diffs so critical symbols are never dropped.
		fqns = a.matchEntityFQNs(ctx, ws, roots, changed, 0)
	}
	if len(fqns) > 0 && a.dmOnto != nil {
		bi, berr := a.dmOnto.ResolveBusinessImpact(ctx, ws, fqns)
		if berr != nil {
			return impact, fmt.Errorf("resolve diff business impact: %w", berr)
		}
		if bi != nil {
			populateImpactRefs(&impact, bi)
		}
		if a.hasCriticalSecurityRole(ctx, ws, fqns) {
			impact.HighRisk = true
		}
	}
	impactedIDs := make(map[string]struct{})
	for _, id := range impact.CriticalRuleIDs {
		impactedIDs[id] = struct{}{}
		if a.ontoSvc != nil {
			node, nerr := a.ontoSvc.GetNode(ctx, ws, id)
			if nerr != nil {
				slog.WarnContext(ctx, "ontology diff gate: critical rule lookup failed", "workspace", ws, "rule", id, "err", nerr)
				continue
			}
			if node.Status == ontodomain.StatusDrifted || node.Status == ontodomain.StatusPlanned {
				impact.DriftedIDs = append(impact.DriftedIDs, node.ID)
			}
		}
	}
	for _, id := range impact.RuleIDs {
		impactedIDs[id] = struct{}{}
	}
	for _, id := range impact.InvariantIDs {
		impactedIDs[id] = struct{}{}
	}
	if a.conformanceSvc != nil {
		results, cerr := a.conformanceSvc.Check(ctx, ws)
		if cerr != nil {
			return impact, fmt.Errorf("conformance check failed: %w", cerr)
		}
		impact.ConformanceErrors = filterHighPrecisionConformance(results, impactedIDs, fqns, changed)
	}
	return impact, nil
}

// filterHighPrecisionConformance blocks only high-precision structural and ontology
// rules scoped to the diff's changed files, packages, and FQNs (ADR-018).
func filterHighPrecisionConformance(
	results []domainmap.ConformanceResult,
	impactedIDs map[string]struct{},
	touchedFQNs []string,
	changedFiles []string,
) []string {
	fqnSet := make(map[string]struct{}, len(touchedFQNs))
	for _, f := range touchedFQNs {
		fqnSet[f] = struct{}{}
	}
	changedDirs := make(map[string]struct{}, len(changedFiles))
	changedFileSet := make(map[string]struct{}, len(changedFiles))
	for _, f := range changedFiles {
		norm := strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(f)), "./")
		if norm == "" {
			continue
		}
		changedFileSet[norm] = struct{}{}
		dir := path.Dir(norm)
		if dir != "." && dir != "" {
			changedDirs[dir] = struct{}{}
		}
	}
	matchesScope := func(target string) bool {
		if _, ok := fqnSet[target]; ok {
			return true
		}
		norm := strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(target)), "./")
		if _, ok := changedFileSet[norm]; ok {
			return true
		}
		for dir := range changedDirs {
			if norm == dir || strings.HasPrefix(norm, dir+"/") || strings.Contains(norm, "/"+dir+"/") || strings.HasSuffix(norm, "/"+dir) {
				return true
			}
		}
		return false
	}

	var errs []string
	for _, res := range results {
		if res.Passed {
			continue
		}
		switch res.Rule {
		case "ddd-layering", "contract-has-implementor":
			for _, v := range res.Violations {
				if matchesScope(v.FQN) {
					errs = append(errs, res.Rule+": "+v.FQN+" ("+v.Message+")")
				}
			}
		case "onto-rules-enforced-and-verified":
			for _, v := range res.Violations {
				if _, ok := impactedIDs[v.FQN]; ok {
					errs = append(errs, res.Rule+": "+v.FQN+" ("+v.Message+")")
				}
			}
		case "onto-critical-security-roles-mapped":
			for _, v := range res.Violations {
				if _, ok := fqnSet[v.FQN]; ok {
					errs = append(errs, res.Rule+": "+v.FQN+" ("+v.Message+")")
				}
			}
		}
	}
	return errs
}

func populateImpactRefs(out *kbapp.DerivedOntologyImpact, bi *dmapp.BusinessImpact) {
	for _, r := range bi.BusinessRules {
		out.RuleIDs = append(out.RuleIDs, r.ID)
		if r.Criticality == string(ontodomain.CriticalityCritical) {
			out.CriticalRuleIDs = append(out.CriticalRuleIDs, r.ID)
			out.HighRisk = true
		}
	}
	for _, inv := range bi.Invariants {
		out.InvariantIDs = append(out.InvariantIDs, inv.ID)
		if inv.Criticality == string(ontodomain.CriticalityCritical) {
			out.CriticalRuleIDs = append(out.CriticalRuleIDs, inv.ID)
			out.HighRisk = true
		}
	}
	out.VerificationTargets = append(out.VerificationTargets, bi.VerificationTargets...)
}

func (a *ontologyWorkflowAdapter) matchEntityFQNs(ctx context.Context, ws string, roots, hints []string, limit int) []string {
	ents, err := a.entities.List(ctx, ws)
	if err != nil || len(ents) == 0 {
		return nil
	}
	normHints := make([]string, 0, len(hints))
	for _, h := range hints {
		n := strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(h)), "./")
		if n != "" {
			normHints = append(normHints, n)
		}
	}
	seen := make(map[string]struct{})
	var fqns []string
	for _, ent := range ents {
		rel := normalizeWorkspaceRelPathAny(roots, ent.File)
		if rel == "" {
			rel = strings.TrimPrefix(filepath.ToSlash(ent.File), "./")
		}
		matched := false
		for _, h := range normHints {
			if rel == h || strings.HasPrefix(rel, strings.TrimSuffix(h, "/")+"/") {
				matched = true
				break
			}
		}
		if !matched {
			continue
		}
		if _, dup := seen[ent.FQN]; dup {
			continue
		}
		seen[ent.FQN] = struct{}{}
		fqns = append(fqns, ent.FQN)
		if limit > 0 && len(fqns) >= limit {
			break
		}
	}
	return fqns
}

func (a *ontologyWorkflowAdapter) hasCriticalSecurityRole(ctx context.Context, ws string, fqns []string) bool {
	if a.pool == nil || len(fqns) == 0 {
		return false
	}
	var exists bool
	err := a.pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM dm_entity_roles
			WHERE workspace_id = $1
			  AND role IN ('http_handler','db_access','secret_read')
			  AND fqn = ANY($2)
		)`, ws, fqns).Scan(&exists)
	return err == nil && exists
}

func extractScopePathHints(card kanban.Card) []string {
	seen := make(map[string]struct{})
	var out []string
	add := func(s string) {
		v := strings.Trim(strings.TrimSpace(s), "`.,;:()")
		if v == "" {
			return
		}
		if _, ok := seen[v]; ok {
			return
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	add(card.ScopeDoc)
	for _, m := range rePathHint.FindAllString(card.Title+" "+card.Description, -1) {
		add(m)
	}
	return out
}

func containsHighRiskHint(text string) bool {
	low := strings.ToLower(text)
	for _, tok := range highRiskTokens {
		if strings.Contains(low, tok) {
			return true
		}
	}
	return false
}

func collectGitChangedFilesAcrossRoots(ctx context.Context, roots []string) []string {
	seen := make(map[string]struct{})
	var all []string
	for _, root := range roots {
		for _, f := range collectGitChangedFiles(ctx, root) {
			if _, ok := seen[f]; ok {
				continue
			}
			seen[f] = struct{}{}
			all = append(all, f)
		}
	}
	return all
}

func detectGitBaseBranch(ctx context.Context, root string) string {
	if out, err := exec.CommandContext(ctx, "git", "-C", root, "symbolic-ref", "--short", "refs/remotes/origin/HEAD").Output(); err == nil {
		ref := strings.TrimPrefix(strings.TrimSpace(string(out)), "origin/")
		if ref != "" {
			return ref
		}
	}
	for _, candidate := range []string{"main", "master"} {
		if exec.CommandContext(ctx, "git", "-C", root, "rev-parse", "--verify", candidate).Run() == nil {
			return candidate
		}
	}
	return ""
}

func collectGitChangedFiles(ctx context.Context, root string) []string {
	seen := make(map[string]struct{})
	var files []string
	addLines := func(args ...string) {
		cmd := exec.CommandContext(ctx, "git", append([]string{"-C", root}, args...)...)
		out, err := cmd.Output()
		if err != nil {
			return
		}
		for _, line := range strings.Split(string(out), "\n") {
			f := strings.TrimSpace(line)
			if f == "" {
				continue
			}
			if _, ok := seen[f]; ok {
				continue
			}
			seen[f] = struct{}{}
			files = append(files, filepath.ToSlash(f))
		}
	}
	addLines("diff", "--name-only", "HEAD")
	addLines("diff", "--name-only", "--cached")
	if base := detectGitBaseBranch(ctx, root); base != "" {
		headOut, err := exec.CommandContext(ctx, "git", "-C", root, "rev-parse", "--abbrev-ref", "HEAD").Output()
		if err == nil && strings.TrimSpace(string(headOut)) != base {
			addLines("diff", "--name-only", base+"...HEAD")
		}
	}
	return files
}
