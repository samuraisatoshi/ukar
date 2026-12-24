package iachttp

import (
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	"bufio"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// ---------------------------------------------------------------------------
// iac.fence-audit
// ---------------------------------------------------------------------------

type fenceAuditReq struct {
	WorkspaceDir string `json:"workspace_dir"`
}

type fenceDomain struct {
	Name     string   `json:"name"`
	Files    []string `json:"files"`
	Overlaps []string `json:"overlaps,omitempty"`
}

type fenceAuditResp struct {
	Domains []fenceDomain `json:"domains"`
}

var tfResourceRe = regexp.MustCompile(`^\s*resource\s+"([^"]+)"\s+"[^"]+"\s*\{`)

// handleFenceAudit classifies .tf files by domain module (directory) and
// reports resource types declared in more than one module (ownership overlap).
func (h *IaCHandlers) handleFenceAudit(w http.ResponseWriter, r *http.Request) {
	var req fenceAuditReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceDir == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_dir is required")
		return
	}

	// domainFiles: dir → []relPath; domainTypes: dir → set of resource types
	domainFiles := map[string][]string{}
	domainTypes := map[string]map[string]bool{}

	err := filepath.WalkDir(req.WorkspaceDir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			name := d.Name()
			if name == "vendor" || name == ".terraform" || strings.HasPrefix(name, ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if filepath.Ext(path) != ".tf" {
			return nil
		}
		rel, _ := filepath.Rel(req.WorkspaceDir, path)
		dir := filepath.Dir(rel)
		if dir == "." {
			dir = "(root)"
		}
		domainFiles[dir] = append(domainFiles[dir], rel)
		if domainTypes[dir] == nil {
			domainTypes[dir] = map[string]bool{}
		}
		types, _ := extractResourceTypes(path)
		for _, t := range types {
			domainTypes[dir][t] = true
		}
		return nil
	})
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, fmt.Sprintf("fence-audit walk: %v", err))
		return
	}

	// Identify resource types owned by more than one domain.
	typeOwners := map[string][]string{}
	for domain, types := range domainTypes {
		for t := range types {
			typeOwners[t] = append(typeOwners[t], domain)
		}
	}
	overlapSet := map[string][]string{} // domain → overlapping types
	for t, owners := range typeOwners {
		if len(owners) > 1 {
			for _, o := range owners {
				overlapSet[o] = append(overlapSet[o], t)
			}
		}
	}

	domains := make([]fenceDomain, 0, len(domainFiles))
	for name, files := range domainFiles {
		domains = append(domains, fenceDomain{
			Name:     name,
			Files:    files,
			Overlaps: overlapSet[name],
		})
	}
	httputil.WriteJSON(w, http.StatusOK, fenceAuditResp{Domains: domains})
}

func extractResourceTypes(path string) ([]string, error) {
	f, err := os.Open(path) //nolint:gosec // path from WalkDir
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var types []string
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		if m := tfResourceRe.FindStringSubmatch(scanner.Text()); m != nil {
			types = append(types, m[1])
		}
	}
	return types, scanner.Err()
}

// ---------------------------------------------------------------------------
// iac.mutable-fields-audit
// ---------------------------------------------------------------------------

type mutableFieldsAuditReq struct {
	WorkspaceDir string `json:"workspace_dir"`
}

type mutableViolation struct {
	Resource string `json:"resource"`
	Field    string `json:"field"`
	Detail   string `json:"detail"`
}

type mutableFieldsAuditResp struct {
	Violations []mutableViolation `json:"violations"`
}

var (
	ignoreChangesRe  = regexp.MustCompile(`ignore_changes\s*=\s*\[([^\]]*)\]`)
	mutableAnnotRe   = regexp.MustCompile(`#\s*mutable[_\s]fields?\s*:\s*(.+)`)
	resourceBlockRe  = regexp.MustCompile(`^\s*resource\s+"[^"]+"\s+"([^"]+)"\s*\{`)
)

// handleMutableFieldsAudit scans .tf files for lifecycle.ignore_changes blocks
// and cross-checks against # mutable_fields: annotations. Fields listed in
// ignore_changes without a matching annotation are reported as violations.
func (h *IaCHandlers) handleMutableFieldsAudit(w http.ResponseWriter, r *http.Request) {
	var req mutableFieldsAuditReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceDir == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_dir is required")
		return
	}

	violations, err := auditMutableFields(req.WorkspaceDir)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, mutableFieldsAuditResp{Violations: violations})
}

func auditMutableFields(root string) ([]mutableViolation, error) {
	var violations []mutableViolation

	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if name := d.Name(); name == ".terraform" || strings.HasPrefix(name, ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if filepath.Ext(path) != ".tf" {
			return nil
		}
		vv, err := scanTFForMutableViolations(path)
		if err == nil {
			violations = append(violations, vv...)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("mutable-fields-audit: walk: %w", err)
	}
	if violations == nil {
		violations = []mutableViolation{}
	}
	return violations, nil
}

func scanTFForMutableViolations(path string) ([]mutableViolation, error) {
	data, err := os.ReadFile(path) //nolint:gosec // path from WalkDir
	if err != nil {
		return nil, err
	}
	content := string(data)
	var violations []mutableViolation

	// Collect mutable_fields annotations.
	annotated := map[string]bool{}
	for _, m := range mutableAnnotRe.FindAllStringSubmatch(content, -1) {
		for _, f := range strings.Split(m[1], ",") {
			annotated[strings.TrimSpace(f)] = true
		}
	}

	// Find resource names and their ignore_changes fields.
	resourceName := "(unknown)"
	for _, m := range resourceBlockRe.FindAllStringSubmatch(content, -1) {
		resourceName = m[1]
	}

	for _, m := range ignoreChangesRe.FindAllStringSubmatch(content, -1) {
		for _, f := range strings.Split(m[1], ",") {
			field := strings.TrimSpace(strings.Trim(f, `" `))
			if field == "" || field == "all" {
				continue
			}
			if !annotated[field] {
				violations = append(violations, mutableViolation{
					Resource: resourceName,
					Field:    field,
					Detail:   fmt.Sprintf("field %q in ignore_changes but not annotated as mutable_field in %s", field, filepath.Base(path)),
				})
			}
		}
	}
	return violations, nil
}
