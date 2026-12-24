package main

// register_secsurf_gate.go — wire the security surface gate of PR create and merge (CD-SECSURF-FIREBASE-PR-GATE).
// A repository that config/secsurf-gate.yaml does not list has no gate. A missing config means no gate; a config that does not parse refuses every PR, with the cause.

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"time"

	appadopr "github.com/samuraisatoshi/ukar/internal/app/adopr"
	secsurfaceapp "github.com/samuraisatoshi/ukar/internal/app/secsurface"
	"github.com/samuraisatoshi/ukar/internal/domain/adopr"
	"github.com/samuraisatoshi/ukar/internal/domain/secsurface"
	secsurfaceinfra "github.com/samuraisatoshi/ukar/internal/infra/secsurface"
)

func buildSecSurfPRGate(deps coreDeps) appadopr.SecurityGate {
	g, err := newSecSurfPRGate(deps, secsurfaceinfra.DefaultGateConfig)
	if err != nil {
		deps.logger.Error("security surface PR gate is unavailable: every PR create and merge is refused", "err", err)
		return brokenGate{err: err}
	}
	return g
}

func newSecSurfPRGate(deps coreDeps, configPath string) (*secsurfaceapp.PRGate, error) {
	raw, err := os.ReadFile(configPath)
	if errors.Is(err, fs.ErrNotExist) {
		// A missing file means no gate: the working directory of ukar-core must not refuse every PR.
		deps.logger.Warn("security surface PR gate config not found: no repository is gated", "path", configPath)
		raw = []byte("version: 1\nrepos: []\n")
	} else if err != nil {
		return nil, fmt.Errorf("read %s: %w", configPath, err)
	}
	cfg, err := secsurfaceinfra.ParseGateConfig(raw)
	if err != nil {
		return nil, err
	}
	var runner secsurfaceapp.ReportRunner = unloadedRunner{}
	if len(cfg.Repos) > 0 { // load the packs only when a repository is gated
		svc, err := buildSecSurfCheck(deps)
		if err != nil { // refuse the listed repositories only, with the cause
			deps.logger.Error("security surface check service is unavailable: gated repositories refuse every PR", "err", err)
			runner = failedRunner{err: err}
		} else {
			runner = svc
		}
	}
	return secsurfaceapp.NewPRGate(secsurfaceapp.GateDeps{
		Config: cfg, Runner: runner, Trees: secsurfTrees{repo: deps.wsRepo},
		BaselinePath: secsurfaceinfra.BaselinePath, WaiversPath: secsurfaceinfra.WaiversPath,
		ParseBaseline: secsurfaceinfra.ParseBaseline, ParseWaivers: secsurfaceinfra.ParseWaivers,
		Now: time.Now,
	})
}

// failedRunner refuses each check with the load error of the check service.
type failedRunner struct{ err error }

func (f failedRunner) RunReport(context.Context, string, string, string) (secsurface.Report, error) {
	return secsurface.Report{}, fmt.Errorf("the check service did not load: %w", f.err)
}

// unloadedRunner is the runner of a config with no repository; the gate never calls it.
type unloadedRunner struct{}

func (unloadedRunner) RunReport(context.Context, string, string, string) (secsurface.Report, error) {
	return secsurface.Report{}, fmt.Errorf("no repository is gated, so the check service is not loaded")
}

// brokenGate refuses every PR with the load error, so a broken config never opens the gate silently.
type brokenGate struct{ err error }

func (brokenGate) Covers(string, string, string) bool { return true }
func (b brokenGate) Check(context.Context, adopr.GateRequest) error {
	return fmt.Errorf("%w: the gate config did not load: %v", adopr.ErrSecurityGate, b.err)
}
