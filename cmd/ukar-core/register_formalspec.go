package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	fsapp "github.com/samuraisatoshi/ukar/internal/app/formalspec"
	ontoapp "github.com/samuraisatoshi/ukar/internal/app/ontology"
	fsdomain "github.com/samuraisatoshi/ukar/internal/domain/formalspec"
	ontodomain "github.com/samuraisatoshi/ukar/internal/domain/ontology"
	wsdomain "github.com/samuraisatoshi/ukar/internal/domain/workspace"
	fsinfra "github.com/samuraisatoshi/ukar/internal/infra/formalspec"
	fshttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/formalspec"
	"github.com/samuraisatoshi/ukar/internal/infra/tlcrs"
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

func resolveWorkspaceRepoRoot(ctx context.Context, wsRepo wsdomain.WorkspaceRepository, wsID, fallback string) string {
	if wsRepo != nil && strings.TrimSpace(wsID) != "" {
		if ws, err := wsRepo.FindByID(ctx, strings.TrimSpace(wsID)); err == nil && ws != nil {
			if r := strings.TrimSpace(ws.GitRoot); r != "" {
				return r
			}
			if d := strings.TrimSpace(ws.Directory); d != "" {
				return d
			}
		}
	}
	return fallback
}

type formalDriftCheckerAdapter struct {
	defaultSvc *fsapp.VerificationService
	svcForWS   func(ctx context.Context, wsID string) *fsapp.VerificationService
}

func (a formalDriftCheckerAdapter) service(ctx context.Context, workspaceID string) *fsapp.VerificationService {
	if a.svcForWS != nil && strings.TrimSpace(workspaceID) != "" {
		if svc := a.svcForWS(ctx, workspaceID); svc != nil {
			return svc
		}
	}
	return a.defaultSvc
}

func (a formalDriftCheckerAdapter) CheckCardFormalDrift(ctx context.Context, workspaceID, cardID string) ([]string, error) {
	reps, err := a.service(ctx, workspaceID).CheckCardDrift(ctx, workspaceID, cardID)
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

func (a formalDriftCheckerAdapter) HasCardVerificationSpec(ctx context.Context, workspaceID, cardID string) (bool, error) {
	reps, err := a.service(ctx, workspaceID).CheckCardDrift(ctx, workspaceID, cardID)
	if err != nil {
		return false, err
	}
	return len(reps) > 0, nil
}

func newVerificationServiceForRoot(root string, onto *ontoapp.Service) *fsapp.VerificationService {
	storeDir := filepath.Join(root, "spec", "verification")
	return fsapp.NewVerificationService(
		fsinfra.NewFSRepoHasher(root),
		fsinfra.NewFSSpecStore(storeDir),
		ontologyDriftRecorder{onto: onto},
	)
}

func buildFormalSpecVerification(mux *http.ServeMux, repoRoot string, wsRepo wsdomain.WorkspaceRepository, onto *ontoapp.Service) formalDriftCheckerAdapter {
	defaultSvc := newVerificationServiceForRoot(repoRoot, onto)
	mc := tlcrs.NewRunner(os.Getenv(tlcrs.EnvBin))
	svcForWS := func(ctx context.Context, wsID string) *fsapp.VerificationService {
		root := resolveWorkspaceRepoRoot(ctx, wsRepo, wsID, repoRoot)
		return newVerificationServiceForRoot(root, onto)
	}
	confForWS := func(ctx context.Context, wsID string) *fsapp.ConformanceService {
		root := resolveWorkspaceRepoRoot(ctx, wsRepo, wsID, repoRoot)
		storeDir := filepath.Join(root, "spec", "verification")
		return fsapp.NewConformanceService(
			root,
			fsinfra.NewFSRepoHasher(root),
			fsinfra.NewFSSpecStore(storeDir),
			mc,
			ontologyDriftRecorder{onto: onto},
		)
	}
	fshttp.NewVerificationHandlers(defaultSvc).
		WithWorkspaceServiceFactory(svcForWS).
		WithConformanceFactory(confForWS).
		Register(mux)
	return formalDriftCheckerAdapter{defaultSvc: defaultSvc, svcForWS: svcForWS}
}
