package secsurfaceapp

// detectors.go — the ports of the detectors and the set of one run (CD-SECSURF-EVALUATOR).
// A detector reads only the commit and the stored state. It never writes, never runs a scan and never reads a live cloud.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"strings"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/secsurface"
)

// PolicyReader is the read-only face of the ICG evaluator.
type PolicyReader interface {
	CollectAllEnvs(ctx context.Context, workspaceID string) ([]icgapp.EnvRuleResult, int, error)
	ActivePolicyIDs(ctx context.Context) (map[string]bool, error)
}

// EntityLister gives the stored ICG entities of a workspace.
type EntityLister interface {
	Entities(ctx context.Context, workspaceID string) ([]icg.Entity, error)
}

// ScanStore gives the raw Snyk result file of a workspace commit. found is false when there is none.
type ScanStore interface {
	Get(ctx context.Context, workspaceID, commit string) (raw []byte, found bool, err error)
}

// DetectorDeps are the inputs of the detectors of one run.
type DetectorDeps struct {
	Tree     TreeReader
	Listing  secsurface.TreeListing
	Policies PolicyReader
	Scans    ScanStore
	Entities EntityLister
	Rules    secsurface.RuleSet
	TBox     icg.TBox
	// Attack path readers (CD-SECSURF-ATTACK-PATHS).
	Edges    EdgeLister
	Auth     AuthModeReader
	Code     CodeGraphReader
	Coverage CallCoverageReader
	EdgeAuth edgeAuthInput
}

// NewDetectors gives one detector for each kind. A nil port gives a detector that fails with an error.
func NewDetectors(d DetectorDeps) map[secsurface.DetectorKind]secsurface.CheckDetector {
	return map[secsurface.DetectorKind]secsurface.CheckDetector{
		secsurface.DetectorFileRule:      &fileRuleDetector{tree: d.Tree, files: d.Listing.Files},
		secsurface.DetectorICGPolicy:     &icgPolicyDetector{policies: d.Policies},
		secsurface.DetectorSnyk:          &snykDetector{scans: d.Scans},
		secsurface.DetectorAttestation:   attestationDetector{},
		secsurface.DetectorOntologyRule:  &ontologyDetector{entities: d.Entities, rules: d.Rules, tbox: d.TBox},
		secsurface.DetectorFirebaseRules: &firebaseRulesDetector{tree: d.Tree, files: d.Listing.Files},
		secsurface.DetectorLeakGuard:     &leakGuardDetector{tree: d.Tree, files: d.Listing.Files},
		secsurface.DetectorAttackPath: attackPathDetector{
			infra: &infraPathDetector{entities: d.Entities, edges: d.Edges, auth: d.Auth, tbox: d.TBox},
			code:  &codePathDetector{graph: d.Code, coverage: d.Coverage, edge: d.EdgeAuth},
		},
	}
}

// attestationDetector: a person must attest; this card has no attestation store, so the verdict is needs_evidence.
type attestationDetector struct{}

func (attestationDetector) Detect(_ context.Context, _ secsurface.Target, c secsurface.Check) secsurface.DetectorResult {
	return secsurface.DetectorResult{Outcomes: []secsurface.Outcome{{Subject: secsurface.SubjectCommit,
		Verdict: secsurface.VerdictNeedsEvidence, Evidence: []string{"an owner attestation is required for check " + c.ID}}}}
}

// digestOf is the SHA-256 of the sorted lines.
func digestOf(lines []string) string {
	sorted := append([]string(nil), lines...)
	sort.Strings(sorted)
	sum := sha256.Sum256([]byte(strings.Join(sorted, "\n")))
	return hex.EncodeToString(sum[:])
}
