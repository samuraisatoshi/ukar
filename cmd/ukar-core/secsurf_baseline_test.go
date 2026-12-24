package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/samuraisatoshi/ukar/internal/domain/secsurface"
	secsurfaceinfra "github.com/samuraisatoshi/ukar/internal/infra/secsurface"
)

// The baseline pool must refuse every write, so the baseline run cannot change the live DB.
func TestReadOnlyPoolRefusesAWrite(t *testing.T) {
	dsn := os.Getenv("UKAR_CONFTEST_PG_DSN")
	if dsn == "" {
		t.Skip("UKAR_CONFTEST_PG_DSN is not set")
	}
	pool, err := readOnlyPool(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	_, err = pool.Exec(context.Background(), "CREATE TABLE secsurf_ro_probe (x int)")
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "25006" {
		t.Fatalf("a write must fail with read_only_sql_transaction (25006): %v", err)
	}
	var n int
	if err := pool.QueryRow(context.Background(), "SELECT 1").Scan(&n); err != nil || n != 1 {
		t.Errorf("a read must work: %d %v", n, err)
	}
}

func TestEncodedBaselineParsesBack(t *testing.T) {
	b := secsurface.Baseline{Version: 1, Entries: []secsurface.BaselineEntry{{Check: "a", Path: "x.rules"}, {Check: "b", Path: "commit"}}}
	for _, in := range []secsurface.Baseline{b, {Version: 1, Entries: []secsurface.BaselineEntry{}}} {
		raw, err := secsurfaceinfra.EncodeBaseline(in)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.HasPrefix(raw, []byte("# Security surface gate baseline.")) {
			t.Errorf("the file must name its generator: %s", raw)
		}
		back, err := secsurfaceinfra.ParseBaseline(raw)
		if err != nil || !reflect.DeepEqual(back, in) {
			t.Errorf("round trip: %+v %v, want %+v", back, err, in)
		}
	}
	if _, err := secsurfaceinfra.EncodeBaseline(secsurface.Baseline{Version: 2}); err == nil {
		t.Error("an invalid baseline must not encode")
	}
	if err := secSurfBaseline(context.Background(), []string{"--workspace", "W"}, &bytes.Buffer{}); err == nil {
		t.Error("--rev is required")
	}
}
