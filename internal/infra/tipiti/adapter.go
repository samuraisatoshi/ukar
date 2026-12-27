package tipiti

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/portability"
)

const (
	// InstallHint directs operators to install the Tipiti CLI binary.
	InstallHint = "install tipiti v1.8+ from https://github.com/samuraisatoshi/tipiti or set TIPITI_BIN"

	defaultCreateTimeout = 10 * time.Minute
	defaultVerifyTimeout = 5 * time.Minute
	defaultProbeTimeout  = 2 * time.Second
	defaultMountTimeout  = 15 * time.Second
)

var _ portability.ArchivePort = (*CLIAdapter)(nil)

// CLIAdapter implements portability.ArchivePort using the Tipiti CLI binary.
type CLIAdapter struct {
	explicitBin   string
	createTimeout time.Duration
	verifyTimeout time.Duration
	mountTimeout  time.Duration
}

// Option customizes a CLIAdapter instance.
type Option func(*CLIAdapter)

// WithBinary pins an explicit Tipiti executable path.
func WithBinary(path string) Option {
	return func(a *CLIAdapter) { a.explicitBin = strings.TrimSpace(path) }
}

// WithTimeouts overrides command execution timeouts.
func WithTimeouts(create, verify, mount time.Duration) Option {
	return func(a *CLIAdapter) {
		if create > 0 {
			a.createTimeout = create
		}
		if verify > 0 {
			a.verifyTimeout = verify
		}
		if mount > 0 {
			a.mountTimeout = mount
		}
	}
}

// NewCLIAdapter constructs a CLIAdapter with safe bounded default timeouts.
func NewCLIAdapter(opts ...Option) *CLIAdapter {
	a := &CLIAdapter{
		createTimeout: defaultCreateTimeout,
		verifyTimeout: defaultVerifyTimeout,
		mountTimeout:  defaultMountTimeout,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(a)
		}
	}
	return a
}

// ResolveBinary locates the tipiti executable using explicit path, TIPITI_BIN, PATH, and Homebrew locations.
func (a *CLIAdapter) ResolveBinary() (string, error) {
	if a.explicitBin != "" {
		return checkExecutable(a.explicitBin)
	}
	if env := strings.TrimSpace(os.Getenv("TIPITI_BIN")); env != "" {
		return checkExecutable(env)
	}
	if found, err := exec.LookPath("tipiti"); err == nil {
		return found, nil
	}
	for _, cand := range []string{"/opt/homebrew/bin/tipiti", "/usr/local/bin/tipiti"} {
		if p, err := checkExecutable(cand); err == nil {
			return p, nil
		}
	}
	return "", fmt.Errorf("%w: %s", portability.ErrTipitiNotFound, InstallHint)
}

func checkExecutable(path string) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("%w: %s (%v); %s", portability.ErrTipitiNotFound, path, err, InstallHint)
	}
	if info.IsDir() || info.Mode()&0o111 == 0 {
		return "", fmt.Errorf("%w: %s is not executable; %s", portability.ErrTipitiNotFound, path, InstallHint)
	}
	return path, nil
}

// Create packs stagingDir into archivePath using Tipiti domain-aware compression.
func (a *CLIAdapter) Create(ctx context.Context, archivePath, stagingDir string, opts portability.CreateOpts) (portability.CreateResult, error) {
	bin, err := a.ResolveBinary()
	if err != nil {
		return portability.CreateResult{}, err
	}
	profile, err := portability.ParseCompressionProfile(string(opts.Profile))
	if err != nil {
		return portability.CreateResult{}, err
	}
	if err := os.MkdirAll(filepath.Dir(archivePath), 0o755); err != nil {
		return portability.CreateResult{}, fmt.Errorf("tipiti create: mkdir parent: %w", err)
	}
	rawBytes, err := dirSize(stagingDir)
	if err != nil {
		return portability.CreateResult{}, fmt.Errorf("tipiti create: measure staging dir: %w", err)
	}
	args := []string{"create", archivePath, stagingDir, "--profile", string(profile)}
	if r := strings.TrimSpace(opts.Crypto.Recipient); r != "" {
		args = append(args, "--recipient", r)
	}
	if pf := strings.TrimSpace(opts.Crypto.PassphraseFile); pf != "" {
		args = append(args, "--passphrase-file", pf)
	}
	if err := runCommand(ctx, a.createTimeout, bin, args...); err != nil {
		_ = os.Remove(archivePath)
		return portability.CreateResult{}, fmt.Errorf("tipiti create failed: %w", err)
	}
	info, err := os.Stat(archivePath)
	if err != nil {
		return portability.CreateResult{}, fmt.Errorf("tipiti create: stat archive: %w", err)
	}
	digest, err := fileSHA256(archivePath)
	if err != nil {
		return portability.CreateResult{}, fmt.Errorf("tipiti create: hash archive: %w", err)
	}
	ratio := 0.0
	if rawBytes > 0 {
		ratio = float64(info.Size()) / float64(rawBytes)
	}
	return portability.CreateResult{
		ArchivePath:     archivePath,
		RawBytes:        rawBytes,
		CompressedBytes: info.Size(),
		Ratio:           ratio,
		SHA256:          digest,
	}, nil
}

// Verify checks Tipiti archive CRC32C and block XXH64 checksums.
func (a *CLIAdapter) Verify(ctx context.Context, archivePath string, crypto portability.CryptoOpenOpts) error {
	bin, err := a.ResolveBinary()
	if err != nil {
		return err
	}
	args := []string{"verify", archivePath}
	if id := strings.TrimSpace(crypto.Identity); id != "" {
		args = append(args, "--identity", id)
	}
	if pf := strings.TrimSpace(crypto.PassphraseFile); pf != "" {
		args = append(args, "--passphrase-file", pf)
	}
	if err := runCommand(ctx, a.verifyTimeout, bin, args...); err != nil {
		return fmt.Errorf("%w: %v", portability.ErrCorruptArchive, err)
	}
	return nil
}

// Probe reports Tipiti executable availability, version, and OS NFSv3 mount tool readiness.
func (a *CLIAdapter) Probe(ctx context.Context) portability.ProbeResult {
	res := portability.ProbeResult{InstallHint: InstallHint}
	tool, ok := detectMountTool()
	res.MountTool = tool
	res.NFSv3Ready = ok
	bin, err := a.ResolveBinary()
	if err != nil {
		return res
	}
	res.BinaryPath = bin
	pctx, cancel := context.WithTimeout(ctx, defaultProbeTimeout)
	defer cancel()
	cmd := exec.CommandContext(pctx, bin, "--version")
	out, err := cmd.Output()
	if err != nil {
		return res
	}
	res.Available = true
	res.Version = strings.TrimSpace(string(out))
	// Built-in loopback NFSv3 RPC (--serve-only) works even without OS mount_nfs.
	res.NFSv3Ready = true
	if res.MountTool == "" {
		res.MountTool = "nfsv3-rpc"
	}
	res.InstallHint = ""
	return res
}

func detectMountTool() (string, bool) {
	var cands []string
	switch runtime.GOOS {
	case "darwin":
		cands = []string{"/sbin/mount_nfs"}
	case "linux":
		cands = []string{"/sbin/mount", "/bin/mount", "/usr/bin/mount"}
	default:
		return "", false
	}
	for _, c := range cands {
		if info, err := os.Stat(c); err == nil && !info.IsDir() {
			return c, true
		}
	}
	if p, err := exec.LookPath("mount"); err == nil && runtime.GOOS == "linux" {
		return p, true
	}
	return "", false
}

func runCommand(ctx context.Context, timeout time.Duration, bin string, args ...string) error {
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(cctx, bin, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if errors.Is(cctx.Err(), context.DeadlineExceeded) {
			return fmt.Errorf("command timed out after %s: %w", timeout, err)
		}
		if msg != "" {
			return fmt.Errorf("%w: %s", err, msg)
		}
		return err
	}
	return nil
}

func dirSize(root string) (int64, error) {
	var total int64
	err := filepath.WalkDir(root, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if info.Mode().IsRegular() {
			total += info.Size()
		}
		return nil
	})
	return total, err
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

