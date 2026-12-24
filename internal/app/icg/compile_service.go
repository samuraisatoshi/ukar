package icgapp

import (
	"context"
	"fmt"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// CompileResult is the outcome of a successful icg.codegen-compile call.
type CompileResult struct {
	FilesWritten []string `json:"files_written"`
	Skipped      []string `json:"skipped"`
	Warnings     []string `json:"warnings"`
}

// ErrCodegenGateClosed is returned by CompileCodegen when the ICG gate is closed
// or the session checklist is incomplete. Carries violations and missing checks.
type ErrCodegenGateClosed struct {
	Violations    []string `json:"violations"`
	MissingChecks []string `json:"missing_checks"`
}

func (e *ErrCodegenGateClosed) Error() string {
	return "icg: gate is closed or checklist incomplete — resolve violations before compiling"
}

// Is allows errors.Is(err, icg.ErrGateClosed) to match.
func (e *ErrCodegenGateClosed) Is(target error) bool {
	return target == icg.ErrGateClosed
}

// CompileCodegen enforces gate-check + session checklist, then writes .tf files.
// outputDir defaults to "generated/terraform/<workspaceID>/<env>" when empty
// — workspace-qualified so two workspaces compiling the same env name never
// collide on disk.
// Returns ErrCodegenGateClosed (with violations) when the gate is not OK.
func (s *Service) CompileCodegen(ctx context.Context, workspaceID, sessionID, env string, types []string, outputDir string) (CompileResult, error) {
	check, err := s.GateCheck(ctx, workspaceID, sessionID, env)
	if err != nil {
		return CompileResult{}, fmt.Errorf("compile: gate-check: %w", err)
	}
	if !check.OK {
		return CompileResult{}, &ErrCodegenGateClosed{
			Violations:    check.Violations,
			MissingChecks: check.MissingChecks,
		}
	}
	if outputDir == "" {
		outputDir = "generated/terraform/" + workspaceID + "/" + env
	}
	codegen := NewICGCodegen(s.store)
	result, err := codegen.Compile(ctx, workspaceID, env, outputDir, types)
	if err != nil {
		return CompileResult{}, err
	}
	_ = s.recordCheck(ctx, workspaceID, sessionID, env, "compile")
	return result, nil
}

// PreviewCodegen renders .tf content without writing to disk.
// Returns a map of filename (e.g. "vpc.tf") to rendered content.
func (s *Service) PreviewCodegen(ctx context.Context, workspaceID, env string, types []string) (map[string]string, error) {
	if err := requireWorkspaceID(workspaceID); err != nil {
		return nil, err
	}
	codegen := NewICGCodegen(s.store)
	return codegen.CompilePreview(ctx, workspaceID, env, types)
}

