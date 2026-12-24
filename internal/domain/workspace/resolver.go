package workspace

import (
	"context"
	"fmt"
	"runtime"
	"strings"
)

// ResolveHints carries optional signals that improve workspace resolution confidence.
type ResolveHints struct {
	SessionGitWorkspaceID string
	CardWorkspaceID       string
	RAGResults            []RAGHit
}

// RAGHit is a lightweight chunk descriptor returned by a RAG metadata search.
type RAGHit struct {
	WorkspaceID string
	Score       float32
}

// WorkspaceCandidate pairs a workspace with a confidence score and the signals
// that contributed to that score.
type WorkspaceCandidate struct {
	Workspace *Workspace
	Score     float32
	Signals   []string
}

// WorkspaceResolution is the outcome of a path-to-workspace resolution attempt.
// When Ambiguous is false, Resolved holds the winning workspace. When Ambiguous
// is true, Candidates is populated and ranked by descending Score.
type WorkspaceResolution struct {
	Resolved   *Workspace
	Ambiguous  bool
	Candidates []WorkspaceCandidate
}

// WorkspaceResolver resolves file paths to their owning workspace using
// directory prefix matching and multi-signal scoring.
type WorkspaceResolver struct {
	repo WorkspaceRepository
}

// NewWorkspaceResolver constructs a resolver backed by repo.
func NewWorkspaceResolver(repo WorkspaceRepository) *WorkspaceResolver {
	return &WorkspaceResolver{repo: repo}
}

const (
	scoreSessionContext  = float32(0.3)
	scoreCardContext     = float32(0.3)
	scoreRAGMetadata     = float32(0.2)
	scoreComponentBonus  = float32(0.1)
	autoResolveThreshold = float32(0.8)
	clearWinnerRatio     = float32(1.5)
)

// ResolveFromAbsPath resolves an absolute path to a workspace via directory
// prefix matching. Returns nil, nil when no workspace owns the path.
func (r *WorkspaceResolver) ResolveFromAbsPath(ctx context.Context, absPath string) (*Workspace, error) {
	w, err := r.repo.FindByDirectoryPrefix(ctx, absPath)
	if err != nil {
		return nil, nil
	}
	return w, nil
}

// ResolveWithScoring resolves a path using multi-signal scoring.
// When a single candidate scores ≥ 0.8 AND leads the runner-up by ≥ 1.5×,
// it is auto-resolved. Otherwise Ambiguous is true and Candidates are ranked.
func (r *WorkspaceResolver) ResolveWithScoring(ctx context.Context, path string, hints ResolveHints) (WorkspaceResolution, error) {
	direct, err := r.repo.FindByDirectoryPrefix(ctx, path)
	if err == nil && direct != nil {
		return WorkspaceResolution{Resolved: direct}, nil
	}

	all, err := r.repo.List(ctx, string(StatusActive))
	if err != nil {
		return WorkspaceResolution{}, fmt.Errorf("workspace resolver: list: %w", err)
	}

	candidates := make([]WorkspaceCandidate, 0, len(all))
	for _, w := range all {
		var score float32
		var signals []string

		for _, hit := range hints.RAGResults {
			if hit.WorkspaceID == w.ID.String() {
				score += scoreRAGMetadata
				signals = append(signals, "rag-metadata")
				break
			}
		}
		if hints.SessionGitWorkspaceID == w.ID.String() {
			score += scoreSessionContext
			signals = append(signals, "session-context")
		}
		if hints.CardWorkspaceID == w.ID.String() {
			score += scoreCardContext
			signals = append(signals, "card-context")
		}
		if w.WorkspaceType == TypeComponent {
			score += scoreComponentBonus
			signals = append(signals, "component-type")
		}
		if score > 0 {
			candidates = append(candidates, WorkspaceCandidate{Workspace: w, Score: score, Signals: signals})
		}
	}

	sortCandidatesByScore(candidates)

	if len(candidates) == 0 {
		// No active workspace scored any signal. Before giving up, check whether
		// an archived workspace directly owns this path by directory prefix — if
		// so, surface it as a visible (but never auto-resolved) candidate instead
		// of a bare, unexplained Ambiguous result (CD-WORKSPACE-RESOLVER-ARCHIVED-FIX).
		if archived, aerr := r.findArchivedDirectoryMatch(ctx, path); aerr == nil && archived != nil {
			return WorkspaceResolution{Ambiguous: true, Candidates: []WorkspaceCandidate{
				{Workspace: archived, Score: 0, Signals: []string{"archived-directory-match"}},
			}}, nil
		}
		return WorkspaceResolution{Ambiguous: true}, nil
	}

	top := candidates[0]
	var secondScore float32
	if len(candidates) > 1 {
		secondScore = candidates[1].Score
	}
	if top.Score >= autoResolveThreshold && (secondScore == 0 || top.Score > secondScore*clearWinnerRatio) {
		return WorkspaceResolution{Resolved: top.Workspace, Candidates: candidates}, nil
	}

	return WorkspaceResolution{Ambiguous: true, Candidates: candidates}, nil
}

// findArchivedDirectoryMatch returns the archived workspace whose Directory is
// the longest prefix of path, or nil if none matches. Unlike
// repo.FindByDirectoryPrefix (which excludes archived workspaces so they
// never silently win auto-resolution), this diagnostic lookup considers every
// workspace so an archived-only match can still be surfaced as a visible,
// non-auto-resolved candidate.
func (r *WorkspaceResolver) findArchivedDirectoryMatch(ctx context.Context, path string) (*Workspace, error) {
	all, err := r.repo.List(ctx, "")
	if err != nil {
		return nil, fmt.Errorf("workspace resolver: list all: %w", err)
	}
	// CD-UKAR-WS-ID-NORMALIZATION: same case-insensitive-filesystem reasoning
	// as PgWorkspaceRepo.FindByDirectoryPrefix — macOS/Windows cwd casing can
	// differ from the stored Directory for the identical directory; Linux
	// paths are genuinely case-sensitive and must not be folded.
	matchPath, matchDir := path, func(d string) string { return d }
	if runtime.GOOS != "linux" {
		matchPath = strings.ToLower(path)
		matchDir = strings.ToLower
	}

	var best *Workspace
	bestLen := -1
	for _, w := range all {
		if w.Status != StatusArchived || w.Directory == "" {
			continue
		}
		if strings.HasPrefix(matchPath, matchDir(w.Directory)) && len(w.Directory) > bestLen {
			best = w
			bestLen = len(w.Directory)
		}
	}
	return best, nil
}

// sortCandidatesByScore sorts candidates descending by score (insertion sort; N is small).
func sortCandidatesByScore(cs []WorkspaceCandidate) {
	for i := 1; i < len(cs); i++ {
		for j := i; j > 0 && cs[j].Score > cs[j-1].Score; j-- {
			cs[j], cs[j-1] = cs[j-1], cs[j]
		}
	}
}
