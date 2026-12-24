// Package runbookapp — export.go: portable serialization of runbooks so a definition
// (steps + type + chain + metadata) can be moved between workspaces/instances, seeded
// into a fresh workspace, or versioned in a repo — without the run history, which is
// audit data that never leaves the instance (CD-RUNBOOK-EXPORT-IMPORT).
package runbookapp

import (
	"context"
	"fmt"

	"github.com/samuraisatoshi/ukar/internal/domain/runbook"
)

// exportBundleVersion is the bundle schema version, bumped on breaking layout changes.
const exportBundleVersion = "1"

// ExportBundle is the serializable envelope of one or more runbook definitions. It is
// plain JSON/YAML — Runbook and its nested types already carry json tags. Run history
// is deliberately excluded (it lives in the audit store, not the definition).
type ExportBundle struct {
	Version  string            `json:"version"`
	Runbooks []runbook.Runbook `json:"runbooks"`
}

// ImportResult reports the per-runbook outcome of importing a bundle.
type ImportResult struct {
	Imported     []string `json:"imported"`                // registered (definition created/updated)
	ChainApplied []string `json:"chain_applied,omitempty"` // chain re-applied in phase 2
	Dangling     []string `json:"dangling_chain,omitempty"`// chain target absent in bundle and workspace
	Skipped      []string `json:"skipped,omitempty"`       // failed validation/register
	Warnings     []string `json:"warnings,omitempty"`
}

// Export returns a portable bundle of the workspace's runbooks. ids selects specific
// runbooks (each fetched by id); when empty, all runbooks are exported. typ further
// filters by runbook type. When redact is true, secret-looking substrings in commands,
// descriptions, expected output and prompt responses are masked ([MASKED]) so a shared
// bundle never carries credentials/PII.
func (s *Service) Export(ctx context.Context, workspaceID string, ids []string, typ runbook.RunbookType, redact bool) (ExportBundle, error) {
	var rbs []runbook.Runbook
	if len(ids) > 0 {
		for _, id := range ids {
			rb, err := s.store.Get(ctx, workspaceID, id)
			if err != nil {
				return ExportBundle{}, fmt.Errorf("runbook_service: export get %q: %w", id, err)
			}
			rbs = append(rbs, rb)
		}
	} else {
		all, err := s.store.List(ctx, workspaceID, false)
		if err != nil {
			return ExportBundle{}, fmt.Errorf("runbook_service: export list: %w", err)
		}
		rbs = all
	}

	out := make([]runbook.Runbook, 0, len(rbs))
	for _, rb := range rbs {
		if typ != "" && rb.Type != typ {
			continue
		}
		if redact {
			rb = redactRunbook(rb)
		}
		out = append(out, rb)
	}
	return ExportBundle{Version: exportBundleVersion, Runbooks: out}, nil
}

// redactRunbook masks secret-looking text in the free-form fields of a runbook while
// leaving structure intact, so the bundle stays valid and importable.
func redactRunbook(rb runbook.Runbook) runbook.Runbook {
	rb.Description = runbook.MaskSecrets(rb.Description)
	steps := make([]runbook.Step, len(rb.Steps))
	for i, st := range rb.Steps {
		st.Command = runbook.MaskSecrets(st.Command)
		st.Expected = runbook.MaskSecrets(st.Expected)
		if len(st.Prompts) > 0 {
			prompts := make([]runbook.Prompt, len(st.Prompts))
			for j, p := range st.Prompts {
				p.Respond = runbook.MaskSecrets(p.Respond)
				prompts[j] = p
			}
			st.Prompts = prompts
		}
		steps[i] = st
	}
	rb.Steps = steps
	return rb
}

// Import registers every runbook of a bundle into workspaceID (idempotent upsert via
// Register, which versions on update). It runs in two phases so cross-referencing
// chains resolve regardless of bundle order and even across cycles:
//
//	Phase 1 — register each runbook with its Chain stripped, so validateChainRefs
//	          (which hard-fails on an unknown target) always passes and every id exists.
//	Phase 2 — re-register the chained runbooks with their Chain now that all targets
//	          exist. A chain target absent from both the bundle and the workspace leaves
//	          that runbook at its phase-1 (chainless) version and is reported as dangling.
//
// The bundle's per-runbook workspace_id is overridden by the target workspace so a
// definition is portable across workspaces.
func (s *Service) Import(ctx context.Context, workspaceID string, bundle ExportBundle) (ImportResult, error) {
	var res ImportResult
	imported := make(map[string]bool, len(bundle.Runbooks))

	for _, rb := range bundle.Runbooks {
		rb.WorkspaceID = workspaceID
		chainless := rb
		chainless.Chain = nil
		if _, err := s.Register(ctx, chainless); err != nil {
			res.Skipped = append(res.Skipped, rb.ID)
			res.Warnings = append(res.Warnings, fmt.Sprintf("%s: %v", rb.ID, err))
			continue
		}
		imported[rb.ID] = true
		res.Imported = append(res.Imported, rb.ID)
	}

	for _, rb := range bundle.Runbooks {
		if len(rb.Chain) == 0 || !imported[rb.ID] {
			continue
		}
		rb.WorkspaceID = workspaceID
		if _, err := s.Register(ctx, rb); err != nil {
			res.Dangling = append(res.Dangling, rb.ID)
			res.Warnings = append(res.Warnings, fmt.Sprintf("%s chain: %v", rb.ID, err))
			continue
		}
		res.ChainApplied = append(res.ChainApplied, rb.ID)
	}
	return res, nil
}
