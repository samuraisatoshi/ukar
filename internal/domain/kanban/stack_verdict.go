package kanban

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// VerdictStatus represents the independent outcome recorded for a patch ID.
type VerdictStatus string

const (
	VerdictPass    VerdictStatus = "PASS"
	VerdictIssues  VerdictStatus = "ISSUES"
	VerdictBlocked VerdictStatus = "BLOCKED"
)

// Sentinel errors returned when recording or validating a stack verdict.
var (
	ErrSelfVerificationForbidden = errors.New("kanban: author and judge must be distinct identities")
	ErrLiveProofRequired         = errors.New("kanban: PASS verdict requires non-empty live_proof")
	ErrInvalidVerdict            = errors.New("kanban: verdict must be PASS, ISSUES, or BLOCKED")
)

// StackVerdict stores one independent verification result anchored on a git patch-id.
type StackVerdict struct {
	ID           string        `json:"id"`
	WorkspaceID  string        `json:"workspace_id"`
	CardID       string        `json:"card_id,omitempty"`
	CommitSHA    string        `json:"commit_sha"`
	PatchID      string        `json:"patch_id"`
	AuthorID     string        `json:"author_id"`
	JudgeID      string        `json:"judge_id"`
	AuthorVendor string        `json:"author_vendor,omitempty"`
	JudgeVendor  string        `json:"judge_vendor,omitempty"`
	Verdict      VerdictStatus `json:"verdict"`
	LiveProof    string        `json:"live_proof,omitempty"`
	EvidenceRef  string        `json:"evidence_ref,omitempty"`
	CreatedAt    time.Time     `json:"created_at"`
}

// StackCommit identifies one commit and its stable git patch-id in a stack.
type StackCommit struct {
	SHA     string `json:"sha"`
	PatchID string `json:"patch_id"`
	Subject string `json:"subject"`
}

// CommitVerdictResult describes the verification status of one stack commit.
type CommitVerdictResult struct {
	SHA      string        `json:"sha"`
	PatchID  string        `json:"patch_id"`
	Subject  string        `json:"subject"`
	Verified bool          `json:"verified"`
	Verdict  VerdictStatus `json:"verdict,omitempty"`
	JudgeID  string        `json:"judge_id,omitempty"`
	Reason   string        `json:"reason,omitempty"`
}

// StackEvaluation summarizes the contiguous bottom-up verified ceiling of a stack.
type StackEvaluation struct {
	Base               string                `json:"base"`
	Head               string                `json:"head"`
	TotalCommits       int                   `json:"total_commits"`
	VerifiedContiguous int                   `json:"verified_contiguous"`
	CeilingSHA         string                `json:"ceiling_sha,omitempty"`
	ReadyToLand        bool                  `json:"ready_to_land"`
	FirstBlockerSHA    string                `json:"first_blocker_sha,omitempty"`
	FirstBlockerReason string                `json:"first_blocker_reason,omitempty"`
	Commits            []CommitVerdictResult `json:"commits"`
}

// StackVerdictRepo persists and queries patch-id verdicts scoped to a workspace.
type StackVerdictRepo interface {
	Save(ctx context.Context, v StackVerdict) error
	LatestByPatchIDs(ctx context.Context, workspaceID string, patchIDs []string) (map[string]StackVerdict, error)
}

// Valid reports whether v is a recognized VerdictStatus.
func (v VerdictStatus) Valid() bool {
	return v == VerdictPass || v == VerdictIssues || v == VerdictBlocked
}

// NewStackVerdict validates domain invariants and constructs a StackVerdict.
func NewStackVerdict(v StackVerdict) (StackVerdict, error) {
	v.WorkspaceID = strings.TrimSpace(v.WorkspaceID)
	v.CardID = strings.TrimSpace(v.CardID)
	v.CommitSHA = strings.TrimSpace(v.CommitSHA)
	v.PatchID = strings.TrimSpace(v.PatchID)
	v.AuthorID = strings.TrimSpace(v.AuthorID)
	v.JudgeID = strings.TrimSpace(v.JudgeID)
	v.AuthorVendor = strings.TrimSpace(v.AuthorVendor)
	v.JudgeVendor = strings.TrimSpace(v.JudgeVendor)
	v.LiveProof = strings.TrimSpace(v.LiveProof)
	v.EvidenceRef = strings.TrimSpace(v.EvidenceRef)
	v.Verdict = VerdictStatus(strings.ToUpper(strings.TrimSpace(string(v.Verdict))))

	if v.WorkspaceID == "" {
		return StackVerdict{}, errors.New("kanban: workspace_id is required")
	}
	if v.CommitSHA == "" || v.PatchID == "" {
		return StackVerdict{}, errors.New("kanban: commit_sha and patch_id are required")
	}
	if v.AuthorID == "" || v.JudgeID == "" {
		return StackVerdict{}, errors.New("kanban: author_id and judge_id are required")
	}
	if !v.Verdict.Valid() {
		return StackVerdict{}, ErrInvalidVerdict
	}
	if strings.EqualFold(v.AuthorID, v.JudgeID) {
		return StackVerdict{}, ErrSelfVerificationForbidden
	}
	if v.Verdict == VerdictPass && v.LiveProof == "" {
		return StackVerdict{}, ErrLiveProofRequired
	}
	if v.CreatedAt.IsZero() {
		v.CreatedAt = time.Now().UTC()
	}
	return v, nil
}

// EvaluateStackCeiling computes the contiguous PASS prefix from base toward head.
func EvaluateStackCeiling(base, head string, commits []StackCommit, latestByPatch map[string]StackVerdict) StackEvaluation {
	eval := StackEvaluation{
		Base:         base,
		Head:         head,
		TotalCommits: len(commits),
		Commits:      make([]CommitVerdictResult, 0, len(commits)),
	}
	blocked := false
	for _, c := range commits {
		res := CommitVerdictResult{
			SHA:     c.SHA,
			PatchID: c.PatchID,
			Subject: c.Subject,
		}
		v, ok := latestByPatch[c.PatchID]
		if !ok {
			res.Reason = "missing independent verdict for patch_id"
		} else {
			res.Verdict = v.Verdict
			res.JudgeID = v.JudgeID
			if v.Verdict == VerdictPass {
				res.Verified = true
			} else {
				res.Reason = fmt.Sprintf("latest verdict is %s", v.Verdict)
			}
		}
		if !blocked {
			if res.Verified {
				eval.VerifiedContiguous++
				eval.CeilingSHA = c.SHA
			} else {
				blocked = true
				eval.FirstBlockerSHA = c.SHA
				eval.FirstBlockerReason = res.Reason
			}
		}
		eval.Commits = append(eval.Commits, res)
	}
	eval.ReadyToLand = len(commits) > 0 && eval.VerifiedContiguous == len(commits)
	return eval
}
