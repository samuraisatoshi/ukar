// Package formalspec provides filesystem-backed spec storage, SHA-256 file hashing,
// and git HEAD commit lookup for verification drift checks (CD-SWARM-14).
package formalspec

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	app "github.com/samuraisatoshi/ukar/internal/app/formalspec"
	domain "github.com/samuraisatoshi/ukar/internal/domain/formalspec"
)

// FSRepoHasher reads git HEAD and SHA-256 file hashes strictly inside repoRoot.
type FSRepoHasher struct {
	repoRoot string
}

var _ app.RepoHasher = (*FSRepoHasher)(nil)

func NewFSRepoHasher(repoRoot string) *FSRepoHasher {
	return &FSRepoHasher{repoRoot: repoRoot}
}

func (h *FSRepoHasher) HeadCommit(ctx context.Context) (string, error) {
	cmd := exec.CommandContext(ctx, "git", "rev-parse", "--short", "HEAD")
	cmd.Dir = h.repoRoot
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("formalspec: git HEAD: %w", err)
	}
	return strings.TrimSpace(string(out)), nil
}

func (h *FSRepoHasher) HashFile(_ context.Context, relPath string) (string, error) {
	clean := filepath.Clean(relPath)
	if filepath.IsAbs(clean) || strings.HasPrefix(clean, "..") {
		return "", fmt.Errorf("formalspec: invalid relative path %q", relPath)
	}
	full := filepath.Join(h.repoRoot, clean)
	raw, err := os.ReadFile(full)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

// FSSpecStore persists VerificationSpec JSON files under baseDir.
type FSSpecStore struct {
	baseDir string
}

var _ app.SpecStore = (*FSSpecStore)(nil)

func NewFSSpecStore(baseDir string) *FSSpecStore {
	return &FSSpecStore{baseDir: baseDir}
}

func (s *FSSpecStore) Save(_ context.Context, spec domain.VerificationSpec) error {
	if err := os.MkdirAll(s.baseDir, 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(spec, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(s.baseDir, spec.ID+".json"), raw, 0o644)
}

func (s *FSSpecStore) Load(_ context.Context, specID string) (domain.VerificationSpec, error) {
	raw, err := os.ReadFile(filepath.Join(s.baseDir, specID+".json"))
	if err != nil {
		return domain.VerificationSpec{}, err
	}
	var spec domain.VerificationSpec
	if err := json.Unmarshal(raw, &spec); err != nil {
		return domain.VerificationSpec{}, err
	}
	return spec, nil
}

func (s *FSSpecStore) ListByCard(_ context.Context, cardID string) ([]domain.VerificationSpec, error) {
	entries, err := os.ReadDir(s.baseDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var out []domain.VerificationSpec
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(s.baseDir, e.Name()))
		if err != nil {
			continue
		}
		var spec domain.VerificationSpec
		if json.Unmarshal(raw, &spec) == nil && spec.CardID == cardID {
			out = append(out, spec)
		}
	}
	return out, nil
}
