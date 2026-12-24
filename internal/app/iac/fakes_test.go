package iacapp

import (
	"context"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/iac"
)

// Compile-time conformance assertions: ensure fakes satisfy the port interfaces
// they stand in for. A build failure here means a port changed and the fake
// needs updating.
var (
	_ iac.ConfigRepo = (*fakeConfigRepo)(nil)
	_ iac.DomainRepo = (*fakeDomainRepo)(nil)
	_ iac.DriftRepo  = (*fakeDriftRepo)(nil)
	_ iac.Inspector  = (*fakeInspector)(nil)
	_ iac.Clock      = fixedClock{}
)

// ---------------------------------------------------------------------------
// fixedClock — deterministic Clock for tests.
// ---------------------------------------------------------------------------

type fixedClock struct{ t time.Time }

func (c fixedClock) Now() time.Time { return c.t }

func newTestClock() fixedClock { return fixedClock{t: time.Unix(1_700_000_000, 0).UTC()} }

// ---------------------------------------------------------------------------
// fakeConfigRepo — in-memory implementation of iac.ConfigRepo.
// ---------------------------------------------------------------------------

type fakeConfigRepo struct {
	keys map[string]iac.ConfigKey // keyed by name+"|"+env
}

func newFakeConfigRepo() *fakeConfigRepo {
	return &fakeConfigRepo{keys: make(map[string]iac.ConfigKey)}
}

func cfgKey(name string, env iac.ConfigEnv) string { return name + "|" + string(env) }

func (f *fakeConfigRepo) Get(_ context.Context, name string, env iac.ConfigEnv) (iac.ConfigKey, error) {
	k, ok := f.keys[cfgKey(name, env)]
	if !ok {
		return iac.ConfigKey{}, iac.ErrNotFound
	}
	return k, nil
}

func (f *fakeConfigRepo) List(_ context.Context, env iac.ConfigEnv) ([]iac.ConfigKey, error) {
	out := make([]iac.ConfigKey, 0)
	for _, k := range f.keys {
		if k.Env == env {
			out = append(out, k)
		}
	}
	return out, nil
}

func (f *fakeConfigRepo) Upsert(_ context.Context, k iac.ConfigKey) error {
	f.keys[cfgKey(k.Name, k.Env)] = k
	return nil
}

func (f *fakeConfigRepo) Delete(_ context.Context, name string, env iac.ConfigEnv) error {
	delete(f.keys, cfgKey(name, env))
	return nil
}

// ---------------------------------------------------------------------------
// fakeDomainRepo — in-memory implementation of iac.DomainRepo.
// ---------------------------------------------------------------------------

type fakeDomainRepo struct {
	domains map[string]iac.IaCDomain
}

func newFakeDomainRepo() *fakeDomainRepo {
	return &fakeDomainRepo{domains: make(map[string]iac.IaCDomain)}
}

func (f *fakeDomainRepo) Get(_ context.Context, name string) (iac.IaCDomain, error) {
	d, ok := f.domains[name]
	if !ok {
		return iac.IaCDomain{}, iac.ErrNotFound
	}
	return d, nil
}

func (f *fakeDomainRepo) List(_ context.Context) ([]iac.IaCDomain, error) {
	out := make([]iac.IaCDomain, 0, len(f.domains))
	for _, d := range f.domains {
		out = append(out, d)
	}
	return out, nil
}

func (f *fakeDomainRepo) Save(_ context.Context, d iac.IaCDomain) error {
	f.domains[d.Name] = d
	return nil
}

// ---------------------------------------------------------------------------
// fakeDriftRepo — in-memory implementation of iac.DriftRepo.
// Stores only the most recent report per domain (Latest semantics).
// ---------------------------------------------------------------------------

type fakeDriftRepo struct {
	reports map[string]iac.DriftReport // keyed by domain name
}

func newFakeDriftRepo() *fakeDriftRepo {
	return &fakeDriftRepo{reports: make(map[string]iac.DriftReport)}
}

func (f *fakeDriftRepo) Save(_ context.Context, domain string, r iac.DriftReport) error {
	f.reports[domain] = r
	return nil
}

func (f *fakeDriftRepo) Latest(_ context.Context, domain string) (iac.DriftReport, error) {
	r, ok := f.reports[domain]
	if !ok {
		return iac.DriftReport{}, iac.ErrNotFound
	}
	return r, nil
}

// ---------------------------------------------------------------------------
// fakeInspector — configurable implementation of iac.Inspector.
// ---------------------------------------------------------------------------

type fakeInspector struct {
	observed map[string]iac.IaCDomain // domain name → observed state
}

func newFakeInspector() *fakeInspector {
	return &fakeInspector{observed: make(map[string]iac.IaCDomain)}
}

func (f *fakeInspector) Observe(_ context.Context, domain string) (iac.IaCDomain, error) {
	d, ok := f.observed[domain]
	if !ok {
		return iac.IaCDomain{}, iac.ErrNotFound
	}
	return d, nil
}
