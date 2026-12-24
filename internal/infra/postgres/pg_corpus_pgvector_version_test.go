package postgres

// Rules under test: 12-Scope-Docs/CD-DOMAINMAP-RAG-SEARCH-WORKSPACE-FILTER.md (Decision 22).

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestPgvectorSupportsIterativeScan(t *testing.T) {
	for version, want := range map[string]bool{
		"0.7.4": false, "0.7.9": false, "0.6.2": false, "0.1.0": false,
		"0.8.0": true, "0.8.6": true, "0.8": true, " 0.9.1 ": true, "0.10.0": true, "1.0.0": true,
	} {
		got, err := pgvectorSupportsIterativeScan(version)
		if err != nil || got != want {
			t.Errorf("%q: got %v, %v; want %v", version, got, err, want)
		}
	}
	for _, bad := range []string{"", "x", "0", "a.b.c", "0.x.1"} {
		if _, err := pgvectorSupportsIterativeScan(bad); err == nil {
			t.Errorf("%q must be rejected, not read as supported or unsupported", bad)
		}
	}
}

func searcherWithVersion(version string, err error, reads *int) *PgCorpusSearcher {
	s := &PgCorpusSearcher{}
	s.pgvectorVersion = func(context.Context) (string, error) {
		*reads++
		return version, err
	}
	return s
}

func TestRequireIterativeScan_AnOldExtensionFailsWithTheRequirementNamed(t *testing.T) {
	reads := 0
	err := searcherWithVersion("0.7.4", nil, &reads).requireIterativeScan(context.Background())
	if !errors.Is(err, ErrPgvectorTooOld) {
		t.Fatalf("err = %v, want ErrPgvectorTooOld", err)
	}
	for _, want := range []string{"0.7.4", "0.8.0", "ALTER EXTENSION vector UPDATE"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("message %q must name %q so the operator knows what to do", err, want)
		}
	}
}

func TestRequireIterativeScan_APassIsRememberedAndAFailureIsNot(t *testing.T) {
	reads := 0
	s := searcherWithVersion("0.8.6", nil, &reads)
	for i := 0; i < 3; i++ {
		if err := s.requireIterativeScan(context.Background()); err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
	}
	if reads != 1 {
		t.Fatalf("%d version reads for 3 searches, want 1: a pass is remembered", reads)
	}

	reads = 0
	old := searcherWithVersion("0.7.0", nil, &reads)
	for i := 0; i < 2; i++ {
		_ = old.requireIterativeScan(context.Background())
	}
	if reads != 2 {
		t.Fatalf("%d version reads for 2 failed searches, want 2: an upgrade must take effect without a restart", reads)
	}
}

func TestRequireIterativeScan_AReadFailureIsAnErrorNotAPass(t *testing.T) {
	boom := errors.New("connection refused")
	reads := 0
	if err := searcherWithVersion("", boom, &reads).requireIterativeScan(context.Background()); !errors.Is(err, boom) {
		t.Fatalf("err = %v, want the read failure", err)
	}
}
