package dmapp

import (
	"context"
	"errors"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

type fakeScopeStates struct {
	states []domainmap.ScopeState
	err    error
}

func (f fakeScopeStates) GetAll(context.Context, string) ([]domainmap.ScopeState, error) {
	return f.states, f.err
}
func (f fakeScopeStates) Save(context.Context, domainmap.ScopeState) error { return nil }

type fakeRoleCoverage struct {
	rows map[string]domainmap.ScopeRoleCoverage
	err  error
}

func (f fakeRoleCoverage) ScopeRoleCoverage(context.Context, string) (map[string]domainmap.ScopeRoleCoverage, error) {
	return f.rows, f.err
}

func TestCallCoverageServiceJoinsRolesAndPropagatesErrors(t *testing.T) {
	goKey := domainmap.ComputeScopeKey("/r/a", "go", domainmap.ExtractModeSyntax)
	tsKey := domainmap.ComputeScopeKey("/r/b", "typescript", domainmap.ExtractModeSyntax)
	svc := NewCallCoverageService(
		fakeScopeStates{states: []domainmap.ScopeState{{ScopeKey: tsKey}, {ScopeKey: goKey}}},
		fakeRoleCoverage{rows: map[string]domainmap.ScopeRoleCoverage{goKey: {NoSpanEntities: 3}}},
	)
	facts, err := svc.CallCoverage(context.Background(), "WS")
	if err != nil || len(facts) != 2 {
		t.Fatalf("facts=%v err=%v", facts, err)
	}
	if facts[0].ScopeKey != goKey || facts[0].Roles == nil || facts[0].Roles.NoSpanEntities != 3 || len(facts[0].Gaps) == 0 {
		t.Errorf("go fact: %+v", facts[0])
	}
	if facts[1].Roles != nil {
		t.Errorf("a scope with no role step on record must have Roles nil: %+v", facts[1])
	}
	boom := errors.New("boom")
	if _, err := NewCallCoverageService(fakeScopeStates{err: boom}, fakeRoleCoverage{}).CallCoverage(context.Background(), "WS"); !errors.Is(err, boom) {
		t.Errorf("a state read error must propagate: %v", err)
	}
	if _, err := NewCallCoverageService(fakeScopeStates{}, fakeRoleCoverage{err: boom}).CallCoverage(context.Background(), "WS"); !errors.Is(err, boom) {
		t.Errorf("a role read error must propagate: %v", err)
	}
}
