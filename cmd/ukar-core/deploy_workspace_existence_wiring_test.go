package main

import (
	"os"
	"regexp"
	"testing"
)

// deployDepsLiteralRe locates the deployhttp.DeployDeps{...} composite literal
// passed to NewDeployHandlers in register_infra.go.
var deployDepsLiteralRe = regexp.MustCompile(`(?s)deployhttp\.DeployDeps\{.*?\n\t\}\)`)

// TestRegisterInfra_WiresWorkspaceExistence is a composition guard (post-review
// fix, 2026-08-29): deploy.manifest-set-write-delegation's delegate-workspace
// existence check fails open (skips validation) when DeployDeps.WorkspaceExistence
// is nil. Production wiring is correct today (register_infra.go sets it to
// wsExistenceAdapter{ws: deps.wsRepo}), but nothing enforced that against a
// future refactor of the literal silently dropping the field — this is an
// authorization port, not an ordinary optional dependency, so a silent
// regression here would reopen the CRITICAL finding the delegate-existence
// check was added to close. register_infra wires a live Postgres pool, so
// this test asserts structurally on the source rather than invoking it.
func TestRegisterInfra_WiresWorkspaceExistence(t *testing.T) {
	src, err := os.ReadFile("register_infra.go")
	if err != nil {
		t.Fatalf("read register_infra.go: %v", err)
	}
	block := deployDepsLiteralRe.Find(src)
	if block == nil {
		t.Fatal("could not locate the deployhttp.DeployDeps{...} composite literal in register_infra.go — " +
			"update deployDepsLiteralRe if the literal's shape changed")
	}
	if !regexp.MustCompile(`WorkspaceExistence:`).Match(block) {
		t.Fatal("register_infra.go's DeployDeps literal no longer wires WorkspaceExistence — " +
			"deploy.manifest-set-write-delegation would fail open on an unknown/typo'd delegate workspace in production")
	}
}
