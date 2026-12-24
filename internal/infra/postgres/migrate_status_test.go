package postgres

import (
	"context"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestMigrationStatus_LineIsTheDocumentedMachineReadableForm(t *testing.T) {
	cases := []struct {
		name   string
		status MigrationStatus
		want   string
	}{
		{"current", NewMigrationStatus(148, false, false, true, 148), "version=148 dirty=false latest=148 known=true"},
		{"nothing applied", NewMigrationStatus(0, false, true, true, 148), "version=none dirty=false latest=148 known=true"},
		{"nothing applied but dirty", NewMigrationStatus(0, true, true, true, 148), "version=none dirty=true latest=148 known=true"},
		{"version 0 wedge", NewMigrationStatus(0, false, false, false, 148), "version=0 dirty=false latest=148 known=false"},
		{"dirty", NewMigrationStatus(57, true, false, true, 148), "version=57 dirty=true latest=148 known=true"},
	}
	for _, tc := range cases {
		if got := tc.status.Line(); got != tc.want {
			t.Errorf("%s: Line() = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestStatSourceVersions_MatchesTheEmbeddedMigrationFiles(t *testing.T) {
	entries, err := os.ReadDir("migrations")
	if err != nil {
		t.Fatalf("read migrations dir: %v", err)
	}
	upFile := regexp.MustCompile(`^(\d+)_.*\.up\.sql$`)
	want := map[uint64]struct{}{}
	var wantLatest uint64
	for _, e := range entries {
		if m := upFile.FindStringSubmatch(e.Name()); m != nil {
			v, _ := strconv.ParseUint(m[1], 10, 64)
			want[v] = struct{}{}
			wantLatest = max(wantLatest, v)
		}
	}

	got, latest, err := statSourceVersions()

	if err != nil {
		t.Fatalf("statSourceVersions: %v", err)
	}
	if latest != wantLatest || len(got) != len(want) {
		t.Fatalf("latest = %d with %d versions, want %d with %d (from the files on disk)", latest, len(got), wantLatest, len(want))
	}
	for v := range want {
		if _, ok := got[v]; !ok {
			t.Fatalf("version %d has a file but is missing from the source walk", v)
		}
	}
	if _, ok := got[0]; ok {
		t.Fatal("version 0 must not be known to the source: no 0000_ migration exists")
	}
}

func TestReadMigrationStatus_UnreachableDatabaseIsAnErrorWithoutLeakingTheSecret(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	_, err := ReadMigrationStatus(ctx, "postgres://ukar:s3cr3t-pw@127.0.0.1:1/ukar?sslmode=disable&connect_timeout=2")

	if err == nil {
		t.Fatal("want an error for an unreachable database, got a status")
	}
	if !strings.Contains(err.Error(), "status connect") {
		t.Fatalf("error = %v, want it to say which step failed", err)
	}
	if strings.Contains(err.Error(), "s3cr3t-pw") {
		t.Fatalf("error leaks the DSN password: %v", err)
	}
}
