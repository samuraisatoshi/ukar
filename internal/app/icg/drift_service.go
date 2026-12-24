package icgapp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// DriftItem is a single entity diverging between ICG and GCP.
type DriftItem struct {
	EntityType string `json:"entity_type"`
	Name       string `json:"name"`
}

// DriftResult is the structured output of icg.test-drift.
type DriftResult struct {
	Env               string      `json:"env"`
	Declared          int         `json:"declared"`
	FoundInGCP        int         `json:"found_in_gcp"`
	MissingInGCP      []DriftItem `json:"missing_in_gcp"`
	UndeclaredInGraph []DriftItem `json:"undeclared_in_graph"`
	Violations        int         `json:"violations"`
	TypesSkipped      []string    `json:"types_skipped,omitempty"`
	TypesTimeout      []string    `json:"types_timeout,omitempty"`
}

// ErrNoGCPCredentials is returned when gcloud ADC is not configured.
var ErrNoGCPCredentials = errors.New("icg: GCP credentials not found — run `gcloud auth application-default login` or set GOOGLE_APPLICATION_CREDENTIALS")

// supportedDriftTypes is the ordered list of entity_type values with a GCP lister.
var supportedDriftTypes = []string{"bucket", "service_account", "vpc", "subnet", "secret"}

// TestDrift compares ICG-declared entities for env against real GCP resources (read-only gcloud).
// Violations (declared in ICG but missing in GCP) are persisted to icg_compliance_runs and
// close the env gate — reusing the W2-2 gate mechanism.
func (s *Service) TestDrift(ctx context.Context, workspaceID, env string, types []string) (DriftResult, error) {
	if err := requireWorkspaceID(workspaceID); err != nil {
		return DriftResult{}, err
	}
	// Step 1: verify GCP credentials via gcloud auth print-access-token.
	credCtx, credCancel := context.WithTimeout(ctx, 10*time.Second)
	defer credCancel()
	if _, err := runCmd(credCtx, ".", "gcloud", "auth", "print-access-token"); err != nil {
		return DriftResult{}, ErrNoGCPCredentials
	}

	// Step 2: load entities and resolve project_id.
	entities, err := s.store.ListEntities(ctx, workspaceID, env, "", "")
	if err != nil {
		return DriftResult{}, fmt.Errorf("icg.test-drift: list entities: %w", err)
	}
	projectID := driftResolveProjectID(entities)
	if projectID == "" {
		return DriftResult{}, fmt.Errorf("icg.test-drift: cannot resolve project_id for env %q — add a 'project' entity with metadata.project_id", env)
	}

	// Step 3: build declared-set per type_id.
	declared := driftBuildDeclared(entities)

	// Step 4: determine types to check.
	checkTypes := supportedDriftTypes
	if len(types) > 0 {
		checkTypes = types
	}

	result := DriftResult{Env: env, Declared: len(entities)}

	for _, t := range checkTypes {
		lister, ok := driftListerFor(t)
		if !ok {
			result.TypesSkipped = append(result.TypesSkipped, t)
			continue
		}

		tCtx, tCancel := context.WithTimeout(ctx, 30*time.Second)
		gcpNames, lErr := lister(tCtx, projectID)
		tCancel()

		if tCtx.Err() == context.DeadlineExceeded {
			result.TypesTimeout = append(result.TypesTimeout, t)
			continue
		}
		if lErr != nil {
			result.TypesSkipped = append(result.TypesSkipped, fmt.Sprintf("%s (gcloud error: %v)", t, lErr))
			continue
		}

		result.FoundInGCP += len(gcpNames)
		gcpSet := driftToSet(gcpNames)
		declSet := driftToSet(declared[t])

		for _, name := range declared[t] {
			if !gcpSet[name] {
				result.MissingInGCP = append(result.MissingInGCP, DriftItem{EntityType: t, Name: name})
			}
		}
		for _, name := range gcpNames {
			if !declSet[name] {
				result.UndeclaredInGraph = append(result.UndeclaredInGraph, DriftItem{EntityType: t, Name: name})
			}
		}
	}

	// Step 5: persist violations and close gate if needed (W2-2 gate reuse).
	result.Violations = len(result.MissingInGCP)
	now := time.Now()
	for _, item := range result.MissingInGCP {
		run := icg.ComplianceRun{
			ID:        fmt.Sprintf("drift-%s-%s-%d", env, item.Name, now.UnixNano()),
			Env:       env,
			PolicyID:  "icg.drift",
			EntityID:  item.Name,
			Status:    "fail",
			Detail:    fmt.Sprintf("entity-declared-not-found: %s/%s declared in ICG not found in GCP", item.EntityType, item.Name),
			CreatedAt: now,
		}
		_ = s.store.InsertComplianceRun(ctx, run)
	}

	if result.Violations > 0 {
		_ = s.store.UpsertGate(ctx, icg.Gate{
			Env:           env,
			Status:        icg.GateClosed,
			BlockedReason: fmt.Sprintf("drift: %d entity/entities declared in ICG not found in GCP", result.Violations),
			UpdatedAt:     now,
		})
	}

	return result, nil
}

// driftResolveProjectID returns the project_id metadata from the first 'project' entity.
func driftResolveProjectID(entities []icg.Entity) string {
	for _, e := range entities {
		if e.TypeID != "project" {
			continue
		}
		var meta map[string]interface{}
		if err := json.Unmarshal(e.Metadata, &meta); err != nil {
			continue
		}
		if pid, ok := meta["project_id"]; ok {
			return fmt.Sprintf("%v", pid)
		}
	}
	return ""
}

// driftBuildDeclared returns a map[type_id][]name from the given entities.
func driftBuildDeclared(entities []icg.Entity) map[string][]string {
	m := make(map[string][]string)
	for _, e := range entities {
		m[e.TypeID] = append(m[e.TypeID], e.Name)
	}
	return m
}

func driftToSet(ss []string) map[string]bool {
	m := make(map[string]bool, len(ss))
	for _, s := range ss {
		m[s] = true
	}
	return m
}

// driftListerFor returns the GCP lister for the given entity type_id.
func driftListerFor(typeID string) (func(context.Context, string) ([]string, error), bool) {
	m := map[string]func(context.Context, string) ([]string, error){
		"bucket":          driftListBuckets,
		"service_account": driftListServiceAccounts,
		"vpc":             driftListNetworks,
		"subnet":          driftListSubnets,
		"secret":          driftListSecrets,
	}
	fn, ok := m[typeID]
	return fn, ok
}

func driftListBuckets(ctx context.Context, projectID string) ([]string, error) {
	out, err := runCmd(ctx, ".", "gsutil", "ls", "-p", projectID)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		line = strings.TrimSpace(line)
		line = strings.TrimSuffix(strings.TrimPrefix(line, "gs://"), "/")
		if line != "" {
			names = append(names, line)
		}
	}
	return names, nil
}

type driftSAEntry struct {
	Email string `json:"email"`
}

func driftListServiceAccounts(ctx context.Context, projectID string) ([]string, error) {
	out, err := runCmd(ctx, ".", "gcloud", "iam", "service-accounts", "list",
		"--project", projectID, "--format=json", "--quiet")
	if err != nil {
		return nil, err
	}
	var items []driftSAEntry
	if jErr := json.Unmarshal([]byte(out), &items); jErr != nil {
		return nil, jErr
	}
	names := make([]string, len(items))
	for i, it := range items {
		names[i] = it.Email
	}
	return names, nil
}

type driftNameEntry struct {
	Name string `json:"name"`
}

func driftListNetworks(ctx context.Context, projectID string) ([]string, error) {
	out, err := runCmd(ctx, ".", "gcloud", "compute", "networks", "list",
		"--project", projectID, "--format=json", "--quiet")
	if err != nil {
		return nil, err
	}
	var items []driftNameEntry
	if jErr := json.Unmarshal([]byte(out), &items); jErr != nil {
		return nil, jErr
	}
	names := make([]string, len(items))
	for i, it := range items {
		names[i] = it.Name
	}
	return names, nil
}

func driftListSubnets(ctx context.Context, projectID string) ([]string, error) {
	out, err := runCmd(ctx, ".", "gcloud", "compute", "networks", "subnets", "list",
		"--project", projectID, "--format=json", "--quiet")
	if err != nil {
		return nil, err
	}
	var items []driftNameEntry
	if jErr := json.Unmarshal([]byte(out), &items); jErr != nil {
		return nil, jErr
	}
	names := make([]string, len(items))
	for i, it := range items {
		names[i] = it.Name
	}
	return names, nil
}

type driftSecretEntry struct {
	Name string `json:"name"`
}

func driftListSecrets(ctx context.Context, projectID string) ([]string, error) {
	out, err := runCmd(ctx, ".", "gcloud", "secrets", "list",
		"--project", projectID, "--format=json", "--quiet")
	if err != nil {
		return nil, err
	}
	var items []driftSecretEntry
	if jErr := json.Unmarshal([]byte(out), &items); jErr != nil {
		return nil, jErr
	}
	names := make([]string, len(items))
	for i, it := range items {
		// GCP secret names are "projects/PROJECT/secrets/NAME" — extract last segment.
		parts := strings.Split(it.Name, "/")
		names[i] = parts[len(parts)-1]
	}
	return names, nil
}
