// Package tlcrs runs the tlc-rs model checker binary. Spec: CD-TLC-RS-NATIVE.
package tlcrs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"

	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/formalspec"
)

// EnvBin is the env var that names the tlc-rs binary.
const EnvBin = "UKAR_TLC_RS_BIN"

// EngineName is the engine name in every answer.
const EngineName = "tlc-rs"

// InstallHint tells the owner how to get the binary.
const InstallHint = "install it with: brew install samuraisatoshi/tap/tlc-rs (upgrade with: brew upgrade tlc-rs), or set " + EnvBin + " to the binary path"

const probeTimeout = 10 * time.Second

var releaseRe = regexp.MustCompile(`release:tlc-rs (\S+)`)

// Binary is a located and checked tlc-rs binary.
type Binary struct {
	Path string
	Info formalspec.EngineInfo
}

// LookPathFunc finds an executable on PATH.
type LookPathFunc func(file string) (string, error)

// Locate finds the binary, reads its version and hashes it. There is no fallback engine.
// A version older than minVersion is refused. Every failure wraps formalspec.ErrEngineUnavailable.
func Locate(env string, lookPath LookPathFunc, minVersion string) (Binary, error) {
	bin, err := locate(env, lookPath, minVersion)
	if err != nil {
		return Binary{}, fmt.Errorf("%w: %w", formalspec.ErrEngineUnavailable, err)
	}
	return bin, nil
}

func locate(env string, lookPath LookPathFunc, minVersion string) (Binary, error) {
	path, err := resolvePath(env, lookPath)
	if err != nil {
		return Binary{}, err
	}
	version, err := probeVersion(path)
	if err != nil {
		return Binary{}, err
	}
	if err := checkMinVersion(version, minVersion); err != nil {
		return Binary{}, fmt.Errorf("tlc-rs at %s is not accepted (need %s or later): %w: %s", path, minVersion, err, InstallHint)
	}
	sum, err := fileSHA256(path)
	if err != nil {
		return Binary{}, fmt.Errorf("hash tlc-rs binary %s: %w", path, err)
	}
	return Binary{Path: path, Info: formalspec.EngineInfo{Name: EngineName, Version: version, SHA256: sum}}, nil
}

func resolvePath(env string, lookPath LookPathFunc) (string, error) {
	if env != "" {
		if !filepath.IsAbs(env) {
			return "", fmt.Errorf("%s must be an absolute path: %q", EnvBin, env)
		}
		info, err := os.Stat(env)
		if err != nil || info.IsDir() {
			return "", fmt.Errorf("%s points to %q, which is not a file: %v", EnvBin, env, err)
		}
		return env, nil
	}
	path, err := lookPath("tlc-rs")
	if err != nil {
		return "", fmt.Errorf("tlc-rs binary not found on PATH: %w: %s", err, InstallHint)
	}
	return path, nil
}

func probeVersion(path string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), probeTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "-h") //nolint:gosec // the path comes from the owner env or PATH
	cmd.Env = cleanEnv()
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("run %s -h: %w", path, err)
	}
	matches := releaseRe.FindAllStringSubmatch(string(out), -1)
	if len(matches) == 0 {
		return "", fmt.Errorf("%s -h has no release line: this is not a tlc-rs binary", path)
	}
	return matches[len(matches)-1][1], nil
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

// cleanEnv gives the child only what it needs. The core env holds secrets.
func cleanEnv() []string {
	env := make([]string, 0, 4)
	for _, k := range []string{"PATH", "HOME", "TMPDIR", "LANG"} {
		if v, ok := os.LookupEnv(k); ok {
			env = append(env, k+"="+v)
		}
	}
	return env
}
