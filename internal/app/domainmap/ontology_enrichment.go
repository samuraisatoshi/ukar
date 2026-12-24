package dmapp

import (
	"context"
	"log/slog"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

func (s *AnalyzeService) enrichOntology(
	ctx context.Context,
	opts domainmap.ExtractOptions,
	entities []domainmap.CodeEntity,
	relations []domainmap.Relation,
	roles []domainmap.EntityRole,
) {
	if s.ontologySink == nil || opts.WorkspaceID == "" {
		return
	}
	if err := runOntologyEnrichmentPass(ctx, s.tagScanner, s.ontologySink, opts, entities, relations, roles); err != nil {
		slog.Warn("analyze: ontology enrichment pass incomplete", "workspace_id", opts.WorkspaceID, "err", err)
	}
}

func runOntologyEnrichmentPass(
	ctx context.Context,
	scanner domainmap.OntologyTagScanner,
	sink OntologyEnrichmentSink,
	opts domainmap.ExtractOptions,
	entities []domainmap.CodeEntity,
	relations []domainmap.Relation,
	roles []domainmap.EntityRole,
) error {
	entityByFQN := make(map[string]domainmap.CodeEntity, len(entities))
	for _, e := range entities {
		entityByFQN[e.FQN] = e
	}

	if scanner != nil {
		tags, err := scanner.ScanScope(ctx, opts.Root, entities)
		if err != nil {
			slog.Warn("analyze: ontology tag scan failed", "root", opts.Root, "err", err)
		} else {
			for _, tag := range tags {
				hash := entityByFQN[tag.EntityFQN].ContentHash
				if rerr := sink.RecordCodeTagBinding(ctx, opts.WorkspaceID, tag, hash); rerr != nil {
					slog.Warn("analyze: record ontology tag failed", "tag", tag.ID, "err", rerr)
				}
			}
		}
	}

	reconcileActiveWorkUnits(ctx, sink, opts.WorkspaceID, entities)
	promoteTestVerifications(ctx, sink, opts.WorkspaceID, entityByFQN, relations)
	linkICGRoles(ctx, sink, opts.WorkspaceID, entityByFQN, roles)
	return nil
}

func reconcileActiveWorkUnits(
	ctx context.Context,
	sink OntologyEnrichmentSink,
	ws string,
	entities []domainmap.CodeEntity,
) {
	units, err := sink.ListActiveWorkUnits(ctx, ws)
	if err != nil || len(units) == 0 {
		return
	}
	for _, unit := range units {
		if strings.TrimSpace(unit.UnitName) == "" {
			continue
		}
		if len(unit.ImplementsRules) == 0 && len(unit.InvariantsRef) == 0 && unit.TargetsCapability == "" {
			continue
		}
		matched := matchUnitToEntities(unit.UnitName, entities)
		for _, ent := range matched {
			_ = sink.PromoteUnitBinding(ctx, ws, unit, ent)
		}
	}
}

func matchUnitToEntities(unitName string, entities []domainmap.CodeEntity) []domainmap.CodeEntity {
	normUnit := normalizeSymbolKey(unitName)
	if normUnit == "" {
		return nil
	}
	var out []domainmap.CodeEntity
	for _, e := range entities {
		if e.Kind == domainmap.EntityKindPackage {
			continue
		}
		normFQN := normalizeSymbolKey(e.FQN)
		normPkgType := normalizeSymbolKey(e.Package + "." + e.Name)
		normName := normalizeSymbolKey(e.Name)
		if normFQN == normUnit || normPkgType == normUnit ||
			strings.HasSuffix(normFQN, "."+normUnit) || strings.HasSuffix(normFQN, "/"+normUnit) ||
			(normName != "" && normName == normUnit) {
			out = append(out, e)
		}
	}
	return out
}

func normalizeSymbolKey(raw string) string {
	s := strings.TrimSpace(strings.ToLower(raw))
	s = strings.ReplaceAll(s, "::", ".")
	s = strings.ReplaceAll(s, "#", ".")
	return s
}

func promoteTestVerifications(
	ctx context.Context,
	sink OntologyEnrichmentSink,
	ws string,
	entityByFQN map[string]domainmap.CodeEntity,
	relations []domainmap.Relation,
) {
	seen := make(map[string]struct{})
	for _, rel := range relations {
		if rel.Kind != domainmap.RelationKindCalls && rel.Kind != domainmap.RelationKindReferences && rel.Kind != domainmap.RelationKindDepends {
			continue
		}
		fromEnt, okFrom := entityByFQN[rel.From]
		toEnt, okTo := entityByFQN[rel.To]
		if !okFrom || !okTo || !isTestEntity(fromEnt) || isTestEntity(toEnt) {
			continue
		}
		key := toEnt.FQN + "<-" + fromEnt.FQN
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		_ = sink.PromoteTestVerification(ctx, ws, toEnt.FQN, toEnt.ContentHash, fromEnt)
	}
}

func isTestEntity(e domainmap.CodeEntity) bool {
	lowerFile := strings.ToLower(e.File)
	for _, suffix := range []string{"_test.go", ".test.ts", ".spec.ts", ".test.tsx", ".spec.tsx", "_test.py", "_test.rs", "_test.c", "test.java"} {
		if strings.HasSuffix(lowerFile, suffix) {
			return true
		}
	}
	if strings.Contains(lowerFile, "/test_") || strings.HasPrefix(lowerFile, "test_") {
		return true
	}
	return strings.HasPrefix(e.Name, "Test") || strings.HasPrefix(e.Name, "test_")
}

func linkICGRoles(
	ctx context.Context,
	sink OntologyEnrichmentSink,
	ws string,
	entityByFQN map[string]domainmap.CodeEntity,
	roles []domainmap.EntityRole,
) {
	if len(roles) == 0 {
		return
	}
	resources, err := sink.ListICGResources(ctx, ws)
	if err != nil || len(resources) == 0 {
		return
	}
	for _, role := range roles {
		ent, ok := entityByFQN[role.FQN]
		if !ok {
			continue
		}
		relKind := icgRelationForRole(role.Role)
		if relKind == "" {
			continue
		}
		res, matched := bestMatchingICGResource(ent, role.Role, resources)
		if !matched {
			continue
		}
		_ = sink.LinkCodeToICG(ctx, ws, ent, res.ID, relKind, role.RuleID)
	}
}

func icgRelationForRole(role domainmap.SecRole) string {
	switch role {
	case domainmap.SecRoleDBAccess:
		return "reads_datastore"
	case domainmap.SecRoleSecretRead:
		return "reads_secret"
	case domainmap.SecRoleHTTPHandler:
		return "exposes_endpoint"
	default:
		return ""
	}
}

func bestMatchingICGResource(ent domainmap.CodeEntity, role domainmap.SecRole, resources []ICGResourceRef) (ICGResourceRef, bool) {
	var best ICGResourceRef
	bestScore := -1
	entText := strings.ToLower(ent.FQN + " " + ent.File + " " + ent.Name)
	for _, res := range resources {
		if !icgMatchesSecRole(role, res) {
			continue
		}
		score := 1
		nameTok := strings.ToLower(res.Name)
		if nameTok != "" && strings.Contains(entText, nameTok) {
			score += 5
		}
		if score > bestScore {
			best, bestScore = res, score
		}
	}
	return best, bestScore >= 0
}

func icgMatchesSecRole(role domainmap.SecRole, res ICGResourceRef) bool {
	hay := strings.ToLower(res.TypeID + " " + res.Name + " " + res.ID)
	switch role {
	case domainmap.SecRoleDBAccess:
		return containsAny(hay, "postgres", "sql", "db", "database", "datastore", "firestore", "redis", "mongo", "bucket", "table", "spanner")
	case domainmap.SecRoleSecretRead:
		return containsAny(hay, "secret", "kms", "vault", "key")
	case domainmap.SecRoleHTTPHandler:
		return containsAny(hay, "cloudrun", "service", "endpoint", "gateway", "ingress", "load_balancer", "api", "route")
	default:
		return false
	}
}

func containsAny(hay string, needles ...string) bool {
	for _, n := range needles {
		if strings.Contains(hay, n) {
			return true
		}
	}
	return false
}
