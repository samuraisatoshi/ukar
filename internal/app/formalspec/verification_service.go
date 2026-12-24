package formalspec

import (
	"context"
	"fmt"

	domain "github.com/samuraisatoshi/ukar/internal/domain/formalspec"
)

// RepoHasher reads the current git HEAD commit and computes SHA-256 hashes of covered files.
type RepoHasher interface {
	HeadCommit(ctx context.Context) (string, error)
	HashFile(ctx context.Context, relPath string) (string, error)
}

// SpecStore persists VerificationSpec records for drift checks.
type SpecStore interface {
	Save(ctx context.Context, spec domain.VerificationSpec) error
	Load(ctx context.Context, specID string) (domain.VerificationSpec, error)
	ListByCard(ctx context.Context, cardID string) ([]domain.VerificationSpec, error)
}

// DriftRecorder forwards detected verification drift into ontology drift tracking.
type DriftRecorder interface {
	RecordVerificationDrift(ctx context.Context, workspaceID string, report domain.DriftReport) error
}

// ScaffoldRequest specifies inputs for generating a VerificationSpec and Spock stub.
type ScaffoldRequest struct {
	ID           string
	CardID       string
	Title        string
	Engine       string
	CoveredFiles []string
	Invariants   []string
	Persist      bool
}

// VerificationService scaffolds verification specs, validates negative mutations,
// and detects drift against covered repository files.
type VerificationService struct {
	hasher   RepoHasher
	store    SpecStore
	recorder DriftRecorder
}

// NewVerificationService constructs a VerificationService (recorder is optional).
func NewVerificationService(hasher RepoHasher, store SpecStore, recorder DriftRecorder) *VerificationService {
	return &VerificationService{hasher: hasher, store: store, recorder: recorder}
}

// Scaffold generates a VerificationSpec bound to HEAD and covered file SHA-256 hashes.
func (s *VerificationService) Scaffold(ctx context.Context, req ScaffoldRequest) (domain.VerificationSpec, string, error) {
	if s.hasher == nil {
		return domain.VerificationSpec{}, "", fmt.Errorf("formalspec: repo hasher not configured")
	}
	commit, err := s.hasher.HeadCommit(ctx)
	if err != nil {
		commit = "unknown"
	}
	hashes := make(map[string]string, len(req.CoveredFiles))
	for _, rel := range req.CoveredFiles {
		h, herr := s.hasher.HashFile(ctx, rel)
		if herr == nil {
			hashes[rel] = h
		}
	}
	spec, err := domain.ScaffoldVerificationSpec(req.ID, req.CardID, req.Title, req.Engine, commit, req.CoveredFiles, hashes, req.Invariants)
	if err != nil {
		return domain.VerificationSpec{}, "", err
	}
	if req.Persist && s.store != nil {
		if err := s.store.Save(ctx, spec); err != nil {
			return domain.VerificationSpec{}, "", err
		}
	}
	return spec, domain.RenderSpockVerificationStub(spec), nil
}

// CheckDrift evaluates drift for one stored VerificationSpec and records drift if found.
func (s *VerificationService) CheckDrift(ctx context.Context, workspaceID, specID string) (domain.DriftReport, error) {
	if s.store == nil || s.hasher == nil {
		return domain.DriftReport{}, fmt.Errorf("formalspec: store or hasher not configured")
	}
	spec, err := s.store.Load(ctx, specID)
	if err != nil {
		return domain.DriftReport{}, err
	}
	rep, err := s.evaluate(ctx, workspaceID, spec)
	return rep, err
}

// CheckCardDrift evaluates drift for every VerificationSpec bound to cardID.
func (s *VerificationService) CheckCardDrift(ctx context.Context, workspaceID, cardID string) ([]domain.DriftReport, error) {
	if s.store == nil || s.hasher == nil {
		return nil, nil
	}
	specs, err := s.store.ListByCard(ctx, cardID)
	if err != nil {
		return nil, err
	}
	reports := make([]domain.DriftReport, 0, len(specs))
	for _, spec := range specs {
		rep, err := s.evaluate(ctx, workspaceID, spec)
		if err != nil {
			return nil, err
		}
		reports = append(reports, rep)
	}
	return reports, nil
}

func (s *VerificationService) evaluate(ctx context.Context, workspaceID string, spec domain.VerificationSpec) (domain.DriftReport, error) {
	commit, err := s.hasher.HeadCommit(ctx)
	if err != nil {
		commit = "unknown"
	}
	cur := make(map[string]string, len(spec.CoveredFiles))
	for _, rel := range spec.CoveredFiles {
		h, herr := s.hasher.HashFile(ctx, rel)
		if herr == nil {
			cur[rel] = h
		}
	}
	rep := domain.DetectDrift(spec, commit, cur)
	if rep.HasDrift && s.recorder != nil {
		_ = s.recorder.RecordVerificationDrift(ctx, workspaceID, rep)
	}
	return rep, nil
}
