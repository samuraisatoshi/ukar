package main

import (
	"context"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"

	fsapp "github.com/samuraisatoshi/ukar/internal/app/formalspec"
	ontoapp "github.com/samuraisatoshi/ukar/internal/app/ontology"
	fsdomain "github.com/samuraisatoshi/ukar/internal/domain/formalspec"
	ontodomain "github.com/samuraisatoshi/ukar/internal/domain/ontology"
	fsinfra "github.com/samuraisatoshi/ukar/internal/infra/formalspec"
	fshttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/formalspec"
)

type ontologyDriftRecorder struct {
	onto *ontoapp.Service
}

func (r ontologyDriftRecorder) RecordVerificationDrift(ctx context.Context, workspaceID string, rep fsdomain.DriftReport) error {
	if r.onto == nil || !rep.HasDrift || strings.TrimSpace(workspaceID) == "" {
		return nil
	}
	edgeID := "drift:formalspec:" + rep.SpecID
	fromID := rep.CardID
	if fromID == "" {
		fromID = rep.SpecID
	}
	_, _ = r.onto.LinkEdge(ctx, ontoapp.LinkEdgeInput{
		ID:          edgeID,
		WorkspaceID: workspaceID,
		FromKind:    ontodomain.EndpointKanbanCard,
		FromID:      fromID,
		ToKind:      ontodomain.EndpointTLASpec,
		ToID:        rep.SpecID,
		Kind:        ontodomain.RelVerifiedBy,
		Status:      ontodomain.StatusDrifted,
		TargetHash:  rep.CurrentCommit,
	})
	_ = r.onto.UpdateEdgeStatus(ctx, workspaceID, edgeID, ontodomain.StatusDrifted, rep.CurrentCommit)
	return nil
}

type formalDriftCheckerAdapter struct {
	svc *fsapp.VerificationService
}

func (a formalDriftCheckerAdapter) CheckCardFormalDrift(ctx context.Context, workspaceID, cardID string) ([]string, error) {
	reps, err := a.svc.CheckCardDrift(ctx, workspaceID, cardID)
	if err != nil {
		return nil, err
	}
	var issues []string
	for _, rep := range reps {
		if !rep.HasDrift {
			continue
		}
		var parts []string
		if len(rep.ChangedFiles) > 0 {
			parts = append(parts, "changed: "+strings.Join(rep.ChangedFiles, ", "))
		}
		if len(rep.MissingFiles) > 0 {
			parts = append(parts, "missing: "+strings.Join(rep.MissingFiles, ", "))
		}
		if len(rep.MutationGaps) > 0 {
			parts = append(parts, "mutations: "+strings.Join(rep.MutationGaps, ", "))
		}
		issues = append(issues, fmt.Sprintf("spec %s (%s)", rep.SpecID, strings.Join(parts, "; ")))
	}
	return issues, nil
}

func buildFormalSpecVerification(mux *http.ServeMux, repoRoot string, onto *ontoapp.Service) formalDriftCheckerAdapter {
	storeDir := filepath.Join(repoRoot, "spec", "verification")
	svc := fsapp.NewVerificationService(
		fsinfra.NewFSRepoHasher(repoRoot),
		fsinfra.NewFSSpecStore(storeDir),
		ontologyDriftRecorder{onto: onto},
	)
	fshttp.NewVerificationHandlers(svc).Register(mux)
	return formalDriftCheckerAdapter{svc: svc}
}
