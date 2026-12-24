package opencodeserve

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

const versionTimeout = 10 * time.Second

// versionReader returns the line `opencode --version` prints, for example
// "opencode v2.3.0". The server has no HTTP path for its version, so the
// Supervisor reads it from the binary it starts and passes it to the Client.
type versionReader func(ctx context.Context, binary string) (string, error)

func readServerVersion(ctx context.Context, binary string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, versionTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, "--version")
	cmd.Env = filterSensitiveEnv(os.Environ())
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("opencodeserve: read the server version with `%s --version`: %w", binary, err)
	}
	line, _, _ := strings.Cut(strings.TrimSpace(string(out)), "\n")
	if line == "" {
		return "", fmt.Errorf("opencodeserve: `%s --version` printed nothing", binary)
	}
	return line, nil
}
