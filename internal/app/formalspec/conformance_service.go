package formalspec

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	domain "github.com/samuraisatoshi/ukar/internal/domain/formalspec"
)

// ProptestScaffoldRequest describes inputs for scaffolding a trace-validation-first test suite.
type ProptestScaffoldRequest struct {
	ID           string
	CardID       string
	Title        string
	SpecModule   string
	Language     domain.ConformanceLanguage
	Actions      []string
	Invariants   []string
	CoveredFiles []string
	Persist      bool
}

// ConformanceVerifyRequest carries workspace-relative paths to verify a production trace against a TLA+ spec.
type ConformanceVerifyRequest struct {
	WorkspaceID       string
	SpecID            string
	CardID            string
	Title             string
	SpecPath          string
	TraceSpecPath     string
	TraceConfigPath   string
	TracePath         string
	CoveragePath      string
	CoveragePctByFile map[string]float64
	CoveredFiles      []string
	Invariants        []string
	PrevSpecTLA       string
	TimeoutSeconds    int
}

// ConformanceVerifyResult reports the conformance verdict and signed SHA-256 attestation.
type ConformanceVerifyResult struct {
	Passed         bool                           `json:"passed"`
	Attestation    domain.VerificationAttestation `json:"attestation"`
	Issues         []string                       `json:"issues,omitempty"`
	PositiveResult domain.CheckResult             `json:"positive_result"`
	NegativeResult domain.CheckResult             `json:"negative_result"`
}

// ConformanceService runs sandboxed tlc-rs trace validation, negative trace mutation,
// coverage checks, and spec-weakening guards without ever executing workspace SUT code.
type ConformanceService struct {
	repoRoot string
	hasher   RepoHasher
	store    SpecStore
	mc       domain.ModelChecker
	recorder DriftRecorder
}

// NewConformanceService wires a ConformanceService bound to repoRoot.
func NewConformanceService(repoRoot string, hasher RepoHasher, store SpecStore, mc domain.ModelChecker, recorder DriftRecorder) *ConformanceService {
	return &ConformanceService{
		repoRoot: repoRoot,
		hasher:   hasher,
		store:    store,
		mc:       mc,
		recorder: recorder,
	}
}

// ScaffoldProptest emits SpecTrace.tla, SpecTrace.cfg, adapter contract, and a starter property test.
func (s *ConformanceService) ScaffoldProptest(ctx context.Context, req ProptestScaffoldRequest) (domain.ProptestScaffoldResult, *domain.VerificationSpec, error) {
	res, err := domain.RenderConformanceScaffold(domain.ProptestScaffoldInput{
		SpecID:       req.ID,
		CardID:       req.CardID,
		SpecModule:   req.SpecModule,
		Language:     req.Language,
		Actions:      req.Actions,
		Invariants:   req.Invariants,
		CoveredFiles: req.CoveredFiles,
	})
	if err != nil {
		return domain.ProptestScaffoldResult{}, nil, err
	}
	if !req.Persist || s.store == nil || s.hasher == nil {
		return res, nil, nil
	}
	commit, err := s.hasher.HeadCommit(ctx)
	if err != nil {
		commit = "unknown"
	}
	hashes := map[string]string{}
	for _, rel := range req.CoveredFiles {
		if h, herr := s.hasher.HashFile(ctx, rel); herr == nil {
			hashes[rel] = h
		}
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = req.SpecModule + " conformance"
	}
	spec, err := domain.ScaffoldVerificationSpec(req.ID, req.CardID, title, "tlc-conformance", commit, req.CoveredFiles, hashes, req.Invariants)
	if err != nil {
		return domain.ProptestScaffoldResult{}, nil, err
	}
	if err := s.store.Save(ctx, spec); err != nil {
		return domain.ProptestScaffoldResult{}, nil, err
	}
	return res, &spec, nil
}

// VerifyConformance validates positive and 1-step mutated traces via sandboxed ModelChecker.Check.
func (s *ConformanceService) VerifyConformance(ctx context.Context, req ConformanceVerifyRequest) (ConformanceVerifyResult, error) {
	if s.mc == nil {
		return ConformanceVerifyResult{}, fmt.Errorf("%w: no model checker configured", domain.ErrEngineUnavailable)
	}
	if strings.TrimSpace(req.SpecID) == "" {
		return ConformanceVerifyResult{}, fmt.Errorf("formalspec: spec_id is required")
	}
	specAbs, err := s.safeFile(req.SpecPath)
	if err != nil {
		return ConformanceVerifyResult{}, fmt.Errorf("invalid spec_path: %w", err)
	}
	traceSpecAbs, err := s.safeFile(req.TraceSpecPath)
	if err != nil {
		return ConformanceVerifyResult{}, fmt.Errorf("invalid trace_spec_path: %w", err)
	}
	traceAbs, err := s.safeFile(req.TracePath)
	if err != nil {
		return ConformanceVerifyResult{}, fmt.Errorf("invalid trace_path: %w", err)
	}
	var cfgAbs string
	if strings.TrimSpace(req.TraceConfigPath) != "" {
		cfgAbs, err = s.safeFile(req.TraceConfigPath)
		if err != nil {
			return ConformanceVerifyResult{}, fmt.Errorf("invalid trace_config_path: %w", err)
		}
	}

	specBytes, err := os.ReadFile(specAbs)
	if err != nil {
		return ConformanceVerifyResult{}, err
	}
	traceSpecBytes, err := os.ReadFile(traceSpecAbs)
	if err != nil {
		return ConformanceVerifyResult{}, err
	}
	traceBytes, err := os.ReadFile(traceAbs)
	if err != nil {
		return ConformanceVerifyResult{}, err
	}
	steps, err := domain.ParseTraceJSONL(traceBytes)
	if err != nil {
		return ConformanceVerifyResult{}, err
	}

	var issues []string
	var covPcts map[string]float64
	if strings.TrimSpace(req.CoveragePath) != "" {
		covAbs, cerr := s.safeFile(req.CoveragePath)
		if cerr != nil {
			return ConformanceVerifyResult{}, fmt.Errorf("invalid coverage_path: %w", cerr)
		}
		covRaw, rerr := os.ReadFile(covAbs)
		if rerr != nil {
			return ConformanceVerifyResult{}, rerr
		}
		var covIssues []string
		covPcts, covIssues = domain.ParseCoverageReport(covRaw, req.CoveredFiles)
		issues = append(issues, covIssues...)
	} else if len(req.CoveragePctByFile) > 0 {
		covPcts = req.CoveragePctByFile
		for _, f := range req.CoveredFiles {
			if covPcts[f] <= 0 {
				issues = append(issues, fmt.Sprintf("zero or missing coverage for %s", f))
			}
		}
	} else if len(req.CoveredFiles) > 0 {
		issues = append(issues, "coverage_path or coverage_pct_by_file is required for covered_files")
	}

	var weakIssues []string
	if strings.TrimSpace(req.PrevSpecTLA) != "" {
		weakIssues = domain.CheckSpecWeakening(req.PrevSpecTLA, string(specBytes))
		issues = append(issues, weakIssues...)
	}

	stageDir, err := os.MkdirTemp("", "ukar-conformance-")
	if err != nil {
		return ConformanceVerifyResult{}, err
	}
	defer os.RemoveAll(stageDir)

	stagedSpec := filepath.Join(stageDir, filepath.Base(specAbs))
	stagedTraceSpec := filepath.Join(stageDir, filepath.Base(traceSpecAbs))
	stagedTrace := filepath.Join(stageDir, "trace.jsonl")
	if err := os.WriteFile(stagedSpec, specBytes, 0o600); err != nil {
		return ConformanceVerifyResult{}, err
	}
	if err := os.WriteFile(stagedTraceSpec, traceSpecBytes, 0o600); err != nil {
		return ConformanceVerifyResult{}, err
	}
	if err := os.WriteFile(stagedTrace, traceBytes, 0o600); err != nil {
		return ConformanceVerifyResult{}, err
	}
	var stagedCfg string
	if cfgAbs != "" {
		cfgBytes, cerr := os.ReadFile(cfgAbs)
		if cerr != nil {
			return ConformanceVerifyResult{}, cerr
		}
		stagedCfg = filepath.Join(stageDir, filepath.Base(cfgAbs))
		if err := os.WriteFile(stagedCfg, cfgBytes, 0o600); err != nil {
			return ConformanceVerifyResult{}, err
		}
	}

	timeout := time.Duration(req.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	traceJSON := filepath.Join(stageDir, "tlcrs-trace.json")

	// 1. Positive trace validation run.
	posRes, err := s.mc.Check(ctx, domain.CheckRequest{
		SpecPath:           stagedTraceSpec,
		ConfigPath:         stagedCfg,
		Timeout:            timeout,
		AuditStrict:        true,
		CheckVacuityStrict: true,
		TraceJSONPath:      traceJSON,
	})
	if err != nil {
		return ConformanceVerifyResult{}, fmt.Errorf("positive conformance run failed: %w", err)
	}
	deadActions := readDeadActions(traceJSON)
	if !posRes.Valid {
		issues = append(issues, fmt.Sprintf("positive trace failed (%s, exit %d)", posRes.Class, posRes.ExitCode))
	}
	if len(deadActions) > 0 {
		issues = append(issues, "dead actions detected: "+strings.Join(deadActions, ", "))
	}

	// 2. Deterministic 1-step negative mutation run (anti-tautology proof).
	mutSteps, mutDesc := domain.BuildNegativeMutationTrace(steps)
	mutBytes, err := domain.EncodeTraceJSONL(mutSteps)
	if err != nil {
		return ConformanceVerifyResult{}, err
	}
	if err := os.WriteFile(stagedTrace, mutBytes, 0o600); err != nil {
		return ConformanceVerifyResult{}, err
	}
	negRes, err := s.mc.Check(ctx, domain.CheckRequest{
		SpecPath:           stagedTraceSpec,
		ConfigPath:         stagedCfg,
		Timeout:            timeout,
		AuditStrict:        true,
		CheckVacuityStrict: true,
	})
	if err != nil {
		return ConformanceVerifyResult{}, fmt.Errorf("negative mutation run failed: %w", err)
	}
	negCaught := !negRes.Valid
	if !negCaught {
		issues = append(issues, fmt.Sprintf("tautological trace validator: negative mutation (%s) passed", mutDesc))
	}

	commit := "unknown"
	fileHashes := map[string]string{}
	if s.hasher != nil {
		if c, herr := s.hasher.HeadCommit(ctx); herr == nil {
			commit = c
		}
		for _, rel := range req.CoveredFiles {
			if h, herr := s.hasher.HashFile(ctx, rel); herr == nil {
				fileHashes[rel] = h
			}
		}
	}

	att := domain.VerificationAttestation{
		SpecID:                 strings.TrimSpace(req.SpecID),
		CardID:                 strings.TrimSpace(req.CardID),
		WorkspaceID:            strings.TrimSpace(req.WorkspaceID),
		SyncCommit:             commit,
		SpecSHA256:             sha256Hex(specBytes),
		TraceSpecSHA256:        sha256Hex(traceSpecBytes),
		TraceSHA256:            sha256Hex(traceBytes),
		CoveredFileHashes:      fileHashes,
		CoveragePctByFile:      covPcts,
		TraceSteps:             len(steps),
		Engine:                 posRes.Engine,
		PositiveTraceValid:     posRes.Valid,
		NegativeMutationCaught: negCaught,
		DeadActions:            deadActions,
		SpecWeakeningIssues:    weakIssues,
		CreatedAt:              time.Now().UTC(),
	}
	att.AttestationSHA256 = att.ComputeAttestationHash()

	passed := len(issues) == 0 && posRes.Valid && negCaught && len(deadActions) == 0 && len(weakIssues) == 0
	if s.store != nil {
		title := strings.TrimSpace(req.Title)
		if title == "" {
			title = att.SpecID
		}
		spec := domain.VerificationSpec{
			ID:           att.SpecID,
			CardID:       att.CardID,
			Title:        title,
			Engine:       "tlc-conformance",
			SyncCommit:   att.SyncCommit,
			CoveredFiles: req.CoveredFiles,
			FileHashes:   fileHashes,
			Invariants:   req.Invariants,
			Mutations:    []domain.MutationCheck{{ID: "auto_1step", Invariant: "trace_conformance", Mutation: mutDesc, Caught: negCaught}},
			Attestation:  &att,
		}
		_ = s.store.Save(ctx, spec)
	}
	if !passed && s.recorder != nil {
		_ = s.recorder.RecordVerificationDrift(ctx, att.WorkspaceID, domain.DriftReport{
			SpecID:        att.SpecID,
			CardID:        att.CardID,
			SyncCommit:    att.SyncCommit,
			CurrentCommit: att.SyncCommit,
			MutationGaps:  issues,
			HasDrift:      true,
		})
	}

	return ConformanceVerifyResult{
		Passed:         passed,
		Attestation:    att,
		Issues:         issues,
		PositiveResult: posRes,
		NegativeResult: negRes,
	}, nil
}

func (s *ConformanceService) safeFile(relOrAbs string) (string, error) {
	p := strings.TrimSpace(relOrAbs)
	if p == "" {
		return "", fmt.Errorf("path is required")
	}
	var abs string
	if filepath.IsAbs(p) {
		abs = filepath.Clean(p)
	} else {
		abs = filepath.Clean(filepath.Join(s.repoRoot, p))
	}
	realRoot, err := filepath.EvalSymlinks(s.repoRoot)
	if err != nil {
		return "", err
	}
	realAbs, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(realRoot, realAbs)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("path escapes workspace root: %s", relOrAbs)
	}
	info, err := os.Stat(realAbs)
	if err != nil || info.IsDir() {
		return "", fmt.Errorf("not a regular file: %s", relOrAbs)
	}
	return realAbs, nil
}

func readDeadActions(path string) []string {
	raw, err := os.ReadFile(path)
	if err != nil || len(raw) == 0 {
		return nil
	}
	var doc struct {
		DeadActions []string `json:"dead_actions"`
	}
	if json.Unmarshal(raw, &doc) != nil {
		return nil
	}
	return doc.DeadActions
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
