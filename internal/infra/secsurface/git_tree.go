package secsurfaceinfra

// git_tree.go — read one commit tree from the git object store, never the working directory
// (CD-SECSURF-STACK-RESOLVER, CD-RELGOV-06). Read only: no fetch, no checkout, no write to the repo.

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"

	"github.com/samuraisatoshi/ukar/internal/domain/secsurface"
)

// GitTreeReader reads the tree of a commit in a local repository with an OID blob cache.
type GitTreeReader struct {
	repo  string
	mu    sync.RWMutex
	cache map[string][]byte
}

// NewGitTreeReader returns a reader for the repository at repo.
func NewGitTreeReader(repo string) *GitTreeReader {
	return &GitTreeReader{repo: repo, cache: map[string][]byte{}}
}

// ResolveCommit gives the full commit id of rev. A missing commit is an error; the reader never fetches.
func (g *GitTreeReader) ResolveCommit(ctx context.Context, rev string) (string, error) {
	if rev == "" || strings.HasPrefix(rev, "-") || strings.ContainsAny(rev, " \t\n\r\x00") {
		return "", fmt.Errorf("git tree: invalid revision %q", rev)
	}
	out, err := g.git(ctx, "rev-parse", "--verify", "--quiet", rev+"^{commit}")
	if err != nil {
		return "", fmt.Errorf("git tree: commit %q is not in the local repository: %w", rev, err)
	}
	return strings.TrimSpace(string(out)), nil
}

// ListFiles lists the blobs of the commit. Submodules are named; symbolic links are skipped and counted.
func (g *GitTreeReader) ListFiles(ctx context.Context, commit string) (secsurface.TreeListing, error) {
	out, err := g.git(ctx, "ls-tree", "-r", "-z", "--long", "--full-tree", commit)
	if err != nil {
		return secsurface.TreeListing{}, fmt.Errorf("git tree: list %s: %w", commit, err)
	}
	var l secsurface.TreeListing
	for _, rec := range bytes.Split(out, []byte{0}) {
		if len(rec) == 0 {
			continue
		}
		meta, path, ok := strings.Cut(string(rec), "\t")
		f := strings.Fields(meta)
		if !ok || len(f) != 4 {
			return secsurface.TreeListing{}, fmt.Errorf("git tree: list %s: bad record %q", commit, meta)
		}
		if f[1] == "commit" {
			l.Submodules = append(l.Submodules, path)
			continue
		}
		if f[1] != "blob" || f[0] == "120000" {
			l.Skipped++
			continue
		}
		size, err := strconv.ParseInt(f[3], 10, 64)
		if err != nil {
			return secsurface.TreeListing{}, fmt.Errorf("git tree: list %s: size of %s: %w", commit, path, err)
		}
		l.Files = append(l.Files, secsurface.TreeFile{Path: path, OID: f[2], Size: size})
	}
	return l, nil
}

// ReadFile reads a blob by its object id, using the in-memory OID cache when populated.
func (g *GitTreeReader) ReadFile(ctx context.Context, f secsurface.TreeFile) ([]byte, error) {
	g.mu.RLock()
	if b, ok := g.cache[f.OID]; ok {
		g.mu.RUnlock()
		return b, nil
	}
	g.mu.RUnlock()
	out, err := g.git(ctx, "cat-file", "blob", f.OID)
	if err != nil {
		return nil, fmt.Errorf("git tree: read %s (%s): %w", f.Path, f.OID, err)
	}
	g.mu.Lock()
	g.cache[f.OID] = out
	g.mu.Unlock()
	return out, nil
}

// ReadBatch fetches all uncached blobs in a single git cat-file --batch call and returns bytes keyed by path.
func (g *GitTreeReader) ReadBatch(ctx context.Context, files []secsurface.TreeFile) (map[string][]byte, error) {
	var missing []string
	seen := map[string]bool{}
	g.mu.RLock()
	for _, f := range files {
		if _, ok := g.cache[f.OID]; !ok && !seen[f.OID] {
			seen[f.OID] = true
			missing = append(missing, f.OID)
		}
	}
	g.mu.RUnlock()

	if len(missing) > 0 {
		if err := g.fetchBatch(ctx, missing); err != nil {
			return nil, err
		}
	}

	out := make(map[string][]byte, len(files))
	g.mu.RLock()
	for _, f := range files {
		b, ok := g.cache[f.OID]
		if !ok {
			g.mu.RUnlock()
			return nil, fmt.Errorf("git tree: batch missing blob %s (%s)", f.Path, f.OID)
		}
		out[f.Path] = b
	}
	g.mu.RUnlock()
	return out, nil
}

func (g *GitTreeReader) fetchBatch(ctx context.Context, oids []string) error {
	args := []string{"-C", g.repo, "-c", "core.fsmonitor=false", "cat-file", "--batch"}
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Env = cleanGitEnv(os.Environ())
	cmd.Stdin = strings.NewReader(strings.Join(oids, "\n") + "\n")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("git tree: batch pipe: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("git tree: batch start: %w", err)
	}

	br := bufio.NewReaderSize(stdout, 64*1024)
	fetched := make(map[string][]byte, len(oids))
	for _, wantOID := range oids {
		hdr, err := br.ReadString('\n')
		if err != nil {
			_ = cmd.Wait()
			return fmt.Errorf("git tree: batch header for %s: %w", wantOID, err)
		}
		hdr = strings.TrimRight(hdr, "\r\n")
		parts := strings.Fields(hdr)
		if len(parts) < 3 || parts[1] == "missing" {
			_ = cmd.Wait()
			return fmt.Errorf("git tree: batch object %s unavailable: %q", wantOID, hdr)
		}
		size, err := strconv.ParseInt(parts[2], 10, 64)
		if err != nil || size < 0 {
			_ = cmd.Wait()
			return fmt.Errorf("git tree: batch bad size for %s: %q", wantOID, hdr)
		}
		data := make([]byte, size)
		if _, err := io.ReadFull(br, data); err != nil {
			_ = cmd.Wait()
			return fmt.Errorf("git tree: batch body for %s: %w", wantOID, err)
		}
		if _, err := br.ReadByte(); err != nil {
			_ = cmd.Wait()
			return fmt.Errorf("git tree: batch terminator for %s: %w", wantOID, err)
		}
		fetched[parts[0]] = data
		fetched[wantOID] = data
	}
	if err := cmd.Wait(); err != nil {
		return fmt.Errorf("git cat-file --batch: %w: %s", err, strings.TrimSpace(stderr.String()))
	}

	g.mu.Lock()
	for k, v := range fetched {
		g.cache[k] = v
	}
	g.mu.Unlock()
	return nil
}

// git runs git in the repository with every GIT_* variable removed, so an outer hook cannot redirect it.
func (g *GitTreeReader) git(ctx context.Context, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", g.repo, "-c", "core.fsmonitor=false"}, args...)...)
	cmd.Env = cleanGitEnv(os.Environ())
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

func cleanGitEnv(env []string) []string {
	out := make([]string, 0, len(env))
	for _, kv := range env {
		if !strings.HasPrefix(kv, "GIT_") {
			out = append(out, kv)
		}
	}
	return out
}
