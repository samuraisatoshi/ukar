package installer

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/samuraisatoshi/ukar/internal/installer/i18n"
)

// macDefaultServerFormula is the fallback Homebrew server when pgvector metadata cannot be read.
const macDefaultServerFormula = "postgresql@18"

// macClientMajors lists the majors whose Homebrew client may be reused, newest first.
var macClientMajors = []int{19, 18, 17, 16, 15, 14, 13}

// Test seams: how many readiness checks to make and how long to wait between them.
var (
	pgReadyAttempts = 30
	pgReadyPause    = func() { time.Sleep(time.Second) }
)

// brewPrefix resolves `brew --prefix <formula>`. A package-level var so tests can stub it past the Runner seam.
var brewPrefix = func(formula string) (string, error) {
	return commandOutput("brew", "--prefix", formula)
}

// brewPgvectorInfoJSON returns `brew info --json=v2 pgvector`. A package-level var so tests stay offline.
var brewPgvectorInfoJSON = func() (string, error) {
	return commandOutput("brew", "info", "--json=v2", "pgvector")
}

// resolveMacServerFormula inspects Homebrew's pgvector metadata and picks the lowest supported postgresql@<N> (>= 16).
// Falls back to macDefaultServerFormula on any error or empty match.
func resolveMacServerFormula() string {
	raw, err := brewPgvectorInfoJSON()
	if err != nil || strings.TrimSpace(raw) == "" {
		return macDefaultServerFormula
	}
	var doc struct {
		Formulae []struct {
			Dependencies      []string `json:"dependencies"`
			BuildDependencies []string `json:"build_dependencies"`
		} `json:"formulae"`
	}
	if err := json.Unmarshal([]byte(raw), &doc); err != nil || len(doc.Formulae) == 0 {
		return macDefaultServerFormula
	}
	pick := func(deps []string) int {
		best := 0
		for _, dep := range deps {
			if !strings.HasPrefix(dep, "postgresql@") {
				continue
			}
			major, err := strconv.Atoi(strings.TrimPrefix(dep, "postgresql@"))
			if err != nil || major < 16 {
				continue
			}
			if best == 0 || major < best {
				best = major
			}
		}
		return best
	}
	if best := pick(doc.Formulae[0].Dependencies); best > 0 {
		return fmt.Sprintf("postgresql@%d", best)
	}
	if best := pick(doc.Formulae[0].BuildDependencies); best > 0 {
		return fmt.Sprintf("postgresql@%d", best)
	}
	return macDefaultServerFormula
}

// prepareServer makes a PostgreSQL server available for this OS and returns the target the bootstrap should use.
func prepareServer(r Runner, pm PkgManager, p pgPlatform) (PgTarget, []string, error) {
	switch p.OS {
	case OSMacOS:
		return prepareMacServer(r, pm, p)
	case OSWindows:
		return prepareWindowsServer(r, pm)
	}
	notes, err := installServerPackage(r, pm)
	return PgTarget{}, notes, err
}

// installServerPackage installs the distro/winget server package only when no psql is on PATH.
func installServerPackage(r Runner, pm PkgManager) ([]string, error) {
	if r.LookPath("psql") {
		return []string{i18n.T(i18n.KeyPgAlreadyPresentNote)}, nil
	}
	_, err := installPkg(r, pm, pkgIDs{
		Winget: "PostgreSQL.PostgreSQL.16", Choco: "postgresql16",
		Apt: "postgresql", Dnf: "postgresql-server", Pacman: "postgresql",
	})
	if err != nil {
		return nil, fmt.Errorf(i18n.T(i18n.KeyPgInstallErrTemplate), err)
	}
	return []string{i18n.T(i18n.KeyPgInstalledNote)}, nil
}

func prepareWindowsServer(r Runner, pm PkgManager) (PgTarget, []string, error) {
	notes, err := installServerPackage(r, pm)
	if err != nil {
		return PgTarget{}, notes, err
	}
	if err := installPgvectorWindows(r); err != nil {
		return PgTarget{}, notes, err
	}
	pgBin := windowsPgBin()
	if pgBin == "" {
		return PgTarget{}, notes, errors.New(i18n.T(i18n.KeyPgBinNotFoundWindows))
	}
	return PgTarget{BinDir: pgBin, AdminUser: "postgres", AdminPassword: "postgres"}, notes, nil
}

// macClientBinDir finds a psql to probe with: the one on PATH, else any installed Homebrew PostgreSQL keg.
func macClientBinDir(r Runner) (string, bool) {
	if r.LookPath("psql") {
		return "", true
	}
	for _, major := range macClientMajors {
		prefix, err := brewPrefix(fmt.Sprintf("postgresql@%d", major))
		if err != nil || prefix == "" {
			continue
		}
		bin := filepath.Join(prefix, "bin")
		if fileExists(filepath.Join(bin, "psql")) {
			return bin, true
		}
	}
	return "", false
}

// prepareMacServer reuses a listening server that already has pgvector, refuses to install beside one that lacks it,
// and otherwise installs and starts a postgresql major supported by Homebrew pgvector.
func prepareMacServer(r Runner, pm PkgManager, p pgPlatform) (PgTarget, []string, error) {
	target := PgTarget{Host: pgDefaultHost, Port: pgDefaultPort}
	if bin, ok := macClientBinDir(r); ok {
		target.BinDir = bin
		code, err := target.readyCode(r)
		if err != nil {
			return target, nil, err
		}
		switch code {
		case 0, 1:
			return reuseMacServer(r, p, target)
		case 2:
			// nothing listens on the endpoint ukar-core uses: provision our own server
		default:
			return target, nil, fmt.Errorf(i18n.T(i18n.KeyPgProbeUnexpectedTemplate), fmt.Sprintf("pg_isready exit code %d", code))
		}
	}
	return installMacServer(r, pm, target)
}

func reuseMacServer(r Runner, p pgPlatform, t PgTarget) (PgTarget, []string, error) {
	err := probeServerPgvector(r, t, p)
	if err == nil {
		return t, []string{fmt.Sprintf(i18n.T(i18n.KeyPgReusedNoteTemplate), t.serverVersion(r))}, nil
	}
	if missing, ok := asPgvectorMissing(err); ok {
		header := fmt.Sprintf(i18n.T(i18n.KeyPgPortBusyTemplate), missing.version, orDefault(missing.major, "<major>"))
		return t, nil, &pgvectorMissingError{message: header + "\n" + missing.message, major: missing.major, version: missing.version}
	}
	return t, nil, err
}

func installMacServer(r Runner, pm PkgManager, target PgTarget) (PgTarget, []string, error) {
	if pm != PkgBrew {
		return target, nil, errors.New(i18n.T(i18n.KeyNoPkgManagerAvailable))
	}
	formula := resolveMacServerFormula()
	if _, err := r.Run("brew", "install", formula, "pgvector"); err != nil {
		return target, nil, fmt.Errorf(i18n.T(i18n.KeyPgInstallErrTemplate), err)
	}
	prefix, err := brewPrefix(formula)
	if err != nil {
		return target, nil, fmt.Errorf(i18n.T(i18n.KeyBrewPrefixErrTemplate), formula, err)
	}
	if prefix == "" {
		return target, nil, fmt.Errorf(i18n.T(i18n.KeyBrewPrefixEmptyTemplate), formula)
	}
	target.BinDir = filepath.Join(prefix, "bin")

	if _, err := r.Run("brew", "services", "start", formula); err != nil {
		return target, nil, fmt.Errorf(i18n.T(i18n.KeyPgServicesStartErrTemplate), formula, err)
	}
	if err := target.waitReady(r); err != nil {
		return target, nil, err
	}
	return target, []string{i18n.T(i18n.KeyPgInstalledNote)}, nil
}

// waitReady polls pg_isready a bounded number of times; the service start is asynchronous.
func (t PgTarget) waitReady(r Runner) error {
	for attempt := 1; attempt <= pgReadyAttempts; attempt++ {
		code, err := t.readyCode(r)
		if err != nil {
			return err
		}
		if code == 0 {
			return nil
		}
		if attempt < pgReadyAttempts {
			pgReadyPause()
		}
	}
	return fmt.Errorf(i18n.T(i18n.KeyPgReadyTimeoutTemplate), pgReadyAttempts)
}

// ukarDatabaseUsable is the read-only check behind the plan's "already installed" state: ukar logs in and the schema is
// current, so an upgrade with pending migrations re-runs the step instead of failing Verify.
func ukarDatabaseUsable(cfg Config, r Runner) bool {
	t, ok := PgTarget{}, false
	switch DetectOS() {
	case OSMacOS:
		var bin string
		bin, ok = macClientBinDir(r)
		t = PgTarget{BinDir: bin}
	case OSWindows:
		bin := windowsPgBin()
		ok = bin != "" || r.LookPath("psql")
		t = PgTarget{BinDir: bin}
	default:
		ok = r.LookPath("psql")
	}
	if !ok {
		return false
	}
	if _, err := t.psqlApp(r, "SELECT 1"); err != nil {
		return false
	}
	_, problem := checkMigrationHealth(cfg, r)
	return problem == ""
}
