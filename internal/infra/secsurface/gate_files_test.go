package secsurfaceinfra

import (
	"errors"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/secsurface"
)

func TestParseGateFiles(t *testing.T) {
	b, err := ParseBaseline([]byte("version: 1\nentries:\n  - {check: rtdb-root-not-open, path: database.rules.json}\n"))
	if err != nil || len(b.Entries) != 1 {
		t.Fatalf("baseline: %+v %v", b, err)
	}
	w, err := ParseWaivers([]byte("version: 1\nwaivers:\n  - {check: c, path: p, reason: r, expires: 2027-01-31, approver: owner}\n"))
	if err != nil || len(w.Waivers) != 1 || w.Waivers[0].Expires != "2027-01-31" {
		t.Fatalf("waivers: %+v %v", w, err)
	}
	bad := map[string]func() error{
		"empty baseline": func() error { _, err := ParseBaseline(nil); return err },
		"unknown key":    func() error { _, err := ParseBaseline([]byte("version: 1\nentries: []\nextra: x\n")); return err },
		"entry unknown key": func() error {
			_, err := ParseBaseline([]byte("version: 1\nentries:\n  - {check: c, path: p, line: 3}\n"))
			return err
		},
		"no version": func() error { _, err := ParseBaseline([]byte("entries: []\n")); return err },
		"waiver no expiry": func() error {
			_, err := ParseWaivers([]byte("version: 1\nwaivers:\n  - {check: c, path: p, reason: r, approver: o}\n"))
			return err
		},
		"waiver typo": func() error {
			_, err := ParseWaivers([]byte("version: 1\nwaivers:\n  - {check: c, path: p, reason: r, expiry: 2027-01-31, approver: o}\n"))
			return err
		},
	}
	for name, f := range bad {
		err := f()
		if !errors.Is(err, secsurface.ErrGateFile) || !strings.Contains(err.Error(), ".ukar/security-surface/") {
			t.Errorf("%s: want ErrGateFile with the file name, got %v", name, err)
		}
	}
}

func TestParseEdgeAuthIsStrict(t *testing.T) {
	ok := "version: 1\nwrappers:\n  - fqn: m/h.RequireToken\n    applied_in: m/app.NewServer\n    covers: [m/h]\n    reason: token on each route\n"
	if e, err := ParseEdgeAuth([]byte(ok)); err != nil || len(e.Wrappers) != 1 {
		t.Fatalf("valid file: %+v %v", e, err)
	}
	for _, bad := range []string{"", ok + "    extra: 1\n", "version: 1\nwrappers: []\n"} {
		if _, err := ParseEdgeAuth([]byte(bad)); !errors.Is(err, secsurface.ErrGateFile) {
			t.Errorf("%q: want ErrGateFile, got %v", bad, err)
		}
	}
}
