package installer

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/installer/i18n"
)

const installCmd = "brew install postgresql@18 pgvector"

func withBrewPgvectorInfo(t *testing.T, fn func() (string, error)) {
	t.Helper()
	prev := brewPgvectorInfoJSON
	brewPgvectorInfoJSON = fn
	t.Cleanup(func() { brewPgvectorInfoJSON = prev })
}

func noBrewKegs(t *testing.T) {
	withBrewPrefix(t, func(string) (string, error) { return "", errors.New("No available formula") })
	withBrewPgvectorInfo(t, func() (string, error) { return "", errors.New("offline") })
}

// brewKegAfterInstall makes `brew --prefix postgresql@18` answer with keg only once the runner has seen `brew install`.
func brewKegAfterInstall(t *testing.T, r *scriptRunner, keg string) {
	t.Helper()
	installed := false
	prev := r.onRun
	r.onRun = func(name string, args []string) {
		if name == "brew" && len(args) > 0 && args[0] == "install" {
			installed = true
		}
		if prev != nil {
			prev(name, args)
		}
	}
	withBrewPrefix(t, func(formula string) (string, error) {
		if installed && formula == "postgresql@18" {
			return keg, nil
		}
		return "", errors.New("not installed")
	})
}

func TestPrepareMacServer_ReusesAListeningServerWhereThePgvectorProbePasses(t *testing.T) {
	noBrewKegs(t)
	r := newScript("psql").on("pg_available_extensions", "1", nil).on("SHOW server_version", "17.2 (Homebrew)", nil)

	target, notes, err := prepareMacServer(r, PkgBrew, macPlatform)

	if err != nil {
		t.Fatalf("prepareMacServer: %v", err)
	}
	if r.count("brew") != 0 {
		t.Fatalf("reused server must not touch brew; runs: %v", r.runs)
	}
	if target.BinDir != "" || target.Host != "localhost" || target.Port != "5432" {
		t.Fatalf("target = %+v, want PATH tools on localhost:5432 (the DSN's endpoint)", target)
	}
	if len(notes) != 1 || !strings.Contains(notes[0], "17.2") {
		t.Fatalf("notes = %v, want the reused server version", notes)
	}
	if at := r.index("pg_isready"); at == -1 || !strings.Contains(strings.Join(r.runs[at], " "), "-h localhost -p 5432") {
		t.Fatalf("readiness must be asked of the DSN's endpoint; runs: %v", r.runs)
	}
}

func TestPrepareMacServer_ReusesAnExistingOlderKegThatWorks(t *testing.T) {
	keg := kegWithPsql(t)
	withBrewPrefix(t, func(formula string) (string, error) {
		if formula == "postgresql@16" {
			return keg, nil
		}
		return "", errors.New("not installed")
	})
	r := newScript().on("pg_available_extensions", "1", nil).on("SHOW server_version", "16.9 (Homebrew)", nil)

	target, _, err := prepareMacServer(r, PkgBrew, macPlatform)

	if err != nil || target.BinDir != filepath.Join(keg, "bin") {
		t.Fatalf("err=%v target=%+v, want the working keg's bin dir reused", err, target)
	}
	if r.count("brew install") != 0 || r.count("brew services") != 0 {
		t.Fatalf("a working server must not be reinstalled or restarted; runs: %v", r.runs)
	}
}

func TestPrepareMacServer_RefusesToInstallBesideAListenerThatLacksPgvector(t *testing.T) {
	noBrewKegs(t)
	r := newScript("psql").on("pg_available_extensions", "", nil).
		on("SHOW server_version", "16.4 (Homebrew)", nil).on("FROM pg_config", "/opt/homebrew/share/postgresql@16", nil)

	_, _, err := prepareMacServer(r, PkgBrew, macPlatform)

	missing, ok := asPgvectorMissing(err)
	if !ok {
		t.Fatalf("err = %v, want the actionable pgvector-missing error", err)
	}
	for _, want := range []string{"16.4", "localhost:5432", "brew services stop postgresql@16", installCmd, "/opt/homebrew/share/postgresql@16/extension"} {
		if !strings.Contains(missing.Error(), want) {
			t.Errorf("message lacks %q:\n%s", want, missing.Error())
		}
	}
	if r.count("brew install") != 0 || r.count("brew services") != 0 {
		t.Fatalf("a second server must not be installed or started; runs: %v", r.runs)
	}
}

func TestPrepareMacServer_ARejectingListenerWeCannotQueryStopsWithoutInstalling(t *testing.T) {
	noBrewKegs(t)
	auth := errors.New("FATAL: password authentication failed")
	r := newScript("psql").on("pg_isready", "", exitCodeErr(1)).on("pg_available_extensions", "", auth)

	_, _, err := prepareMacServer(r, PkgBrew, macPlatform)

	var unreachable *pgUnreachableError
	if !errors.As(err, &unreachable) || r.count("brew install") != 0 {
		t.Fatalf("err=%v runs=%v, want a pgUnreachableError and no install", err, r.runs)
	}
}

func TestPrepareMacServer_InstallsAndStartsPostgresql17WhenNothingListens(t *testing.T) {
	keg := kegWithPsql(t)
	pauses := withFastReadiness(t, 5)
	r := newScript("psql").on("pg_isready", "", exitCodeErr(2), 2).on("pg_isready", "accepting", nil)
	brewKegAfterInstall(t, r, keg)

	target, notes, err := prepareMacServer(r, PkgBrew, macPlatform)

	if err != nil {
		t.Fatalf("prepareMacServer: %v", err)
	}
	install, start := r.index(installCmd), r.index("brew services start postgresql@18")
	if install == -1 || start <= install {
		t.Fatalf("want install before service start; runs: %v", r.runs)
	}
	if *pauses != 1 || r.count("pg_isready") != 3 {
		t.Fatalf("pauses=%d pg_isready calls=%d, want 1 pause and 3 checks (listener probe, one miss, ready)", *pauses, r.count("pg_isready"))
	}
	wantBin := filepath.Join(keg, "bin")
	if target.BinDir != wantBin {
		t.Fatalf("BinDir = %q, want the postgresql@18 keg's bin %q", target.BinDir, wantBin)
	}
	if last := r.runs[len(r.runs)-1]; last[0] != filepath.Join(wantBin, "pg_isready") {
		t.Fatalf("readiness must use the keg's pg_isready, ran %v", last)
	}
	if len(notes) != 1 || notes[0] != i18n.T(i18n.KeyPgInstalledNote) {
		t.Fatalf("notes = %v", notes)
	}
}

func TestPrepareMacServer_FreshMachineWithNoClientGoesStraightToInstall(t *testing.T) {
	keg := kegWithPsql(t)
	withFastReadiness(t, 3)
	r := newScript()
	brewKegAfterInstall(t, r, keg)

	_, _, err := prepareMacServer(r, PkgBrew, macPlatform)

	if err != nil {
		t.Fatalf("prepareMacServer: %v", err)
	}
	if first := r.runs[0]; strings.Join(first, " ") != installCmd {
		t.Fatalf("first command = %v, want %q (no client to ask whether something listens)", first, installCmd)
	}
}

func TestPrepareMacServer_ReadinessIsBounded(t *testing.T) {
	keg := kegWithPsql(t)
	pauses := withFastReadiness(t, 4)
	r := newScript().on("pg_isready", "", exitCodeErr(2))
	brewKegAfterInstall(t, r, keg)

	_, _, err := prepareMacServer(r, PkgBrew, macPlatform)

	if err == nil || !strings.Contains(err.Error(), "4 checks") {
		t.Fatalf("err = %v, want a readiness timeout naming the 4 checks", err)
	}
	if *pauses != 3 || r.count("pg_isready") != 4 {
		t.Fatalf("pauses=%d checks=%d, want 3 pauses between 4 checks and no unbounded loop", *pauses, r.count("pg_isready"))
	}
}

func TestPrepareMacServer_ServiceStartFailureIsPropagatedNotIgnored(t *testing.T) {
	keg := kegWithPsql(t)
	r := newScript().on("brew services start", "", errors.New("Bootstrap failed: 5"))
	brewKegAfterInstall(t, r, keg)

	_, _, err := prepareMacServer(r, PkgBrew, macPlatform)

	if err == nil || !strings.Contains(err.Error(), "brew services start postgresql@18") || !strings.Contains(err.Error(), "Bootstrap failed: 5") {
		t.Fatalf("err = %v, want the start failure with its cause", err)
	}
	if r.count("pg_isready") != 0 {
		t.Fatalf("no readiness wait after a failed start; runs: %v", r.runs)
	}
}

func TestPrepareMacServer_BrewInstallFailureStopsBeforeStartingAnything(t *testing.T) {
	noBrewKegs(t)
	r := newScript().on(installCmd, "", errors.New("brew install: exit status 1 — Error: pgvector: no bottle"))

	_, _, err := prepareMacServer(r, PkgBrew, macPlatform)

	if err == nil || !strings.Contains(err.Error(), "no bottle") || r.count("brew services") != 0 {
		t.Fatalf("err=%v runs=%v, want the brew failure and no service start", err, r.runs)
	}
}

func TestPrepareMacServer_WithoutHomebrewItStopsWithTheNoPackageManagerMessage(t *testing.T) {
	noBrewKegs(t)
	r := newScript()

	_, _, err := prepareMacServer(r, PkgNone, macPlatform)

	if err == nil || err.Error() != i18n.T(i18n.KeyNoPkgManagerAvailable) || len(r.runs) != 0 {
		t.Fatalf("err=%v runs=%v", err, r.runs)
	}
}

func TestPrepareMacServer_AnUnexpectedReadinessCodeIsAnError(t *testing.T) {
	noBrewKegs(t)
	r := newScript("psql").on("pg_isready", "", exitCodeErr(3))

	_, _, err := prepareMacServer(r, PkgBrew, macPlatform)

	if err == nil || !strings.Contains(err.Error(), "exit code 3") || r.count("brew install") != 0 {
		t.Fatalf("err=%v runs=%v", err, r.runs)
	}
}

func TestMacBootstrapUsesThePostgresql17KegToolsEverywhere(t *testing.T) {
	keg := kegWithPsql(t)
	withFastReadiness(t, 3)
	cfg := Config{UKARDir: stubMigrateUKARDir(t)}
	r := newScript().on("pg_isready", "", exitCodeErr(2), 1).on("pg_available_extensions", "1", nil)
	brewKegAfterInstall(t, r, keg)

	target, _, err := prepareMacServer(r, PkgBrew, macPlatform)
	if err == nil {
		_, err = bootstrapDatabase(cfg, r, macPlatform, target)
	}

	if err != nil {
		t.Fatalf("flow: %v", err)
	}
	wantPsql := filepath.Join(keg, "bin", "psql")
	for _, run := range r.runs {
		if strings.HasSuffix(run[0], "psql") && run[0] != wantPsql {
			t.Fatalf("psql ran from %q, want the postgresql@18 keg's %q everywhere", run[0], wantPsql)
		}
	}
	if r.count(wantPsql) < 5 {
		t.Fatalf("expected probe, role, db check, db create and extension via the keg psql; runs: %v", r.runs)
	}
}

func TestPrepareServer_LinuxInstallsThePackageOnlyWhenPsqlIsMissing(t *testing.T) {
	linux := pgPlatform{OS: OSLinux, PM: PkgApt}

	missing := newScript()
	if _, notes, err := prepareServer(missing, PkgApt, linux); err != nil || missing.index("sudo apt-get install -y postgresql") != 0 || notes[0] != i18n.T(i18n.KeyPgInstalledNote) {
		t.Fatalf("without psql: err=%v notes=%v runs=%v, want an apt install", err, notes, missing.runs)
	}

	present := newScript("psql")
	if _, notes, err := prepareServer(present, PkgApt, linux); err != nil || len(present.runs) != 0 || notes[0] != i18n.T(i18n.KeyPgAlreadyPresentNote) {
		t.Fatalf("with psql: err=%v notes=%v runs=%v, want no install", err, notes, present.runs)
	}
}

func postgresDep(t *testing.T, cfg Config, r Runner) Dependency {
	t.Helper()
	for _, d := range BuildPlan(cfg, r) {
		if d.Key == DepPostgres {
			return d
		}
	}
	t.Fatal("plan has no postgres dependency")
	return Dependency{}
}

func TestBuildPlan_PostgresIsInstalledOnlyWhenTheUkarLoginWorksAndTheSchemaIsCurrent(t *testing.T) {
	noBrewKegs(t)
	const current = "version=148 dirty=false latest=148 known=true"
	cases := []struct {
		name          string
		r             *scriptRunner
		withMigrate   bool
		wantInstalled bool
	}{
		{"login works and schema current", newScript("psql").on(" status", current, nil), true, true},
		{"upgrade: login works but migrations are pending", newScript("psql").on(" status", "version=100 dirty=false latest=148 known=true", nil), true, false},
		{"login works but the schema is dirty", newScript("psql").on(" status", "version=57 dirty=true latest=148 known=true", nil), true, false},
		{"login works but the version is wedged at 0", newScript("psql").on(" status", "version=0 dirty=false latest=148 known=false", nil), true, false},
		{"login works but status is unreadable", newScript("psql").on(" status", "nonsense", nil), true, false},
		{"login works but ukar-migrate is missing", newScript("psql"), false, false},
		{"psql on PATH but the ukar login fails", newScript("psql").on("SELECT 1", "", errors.New("FATAL: password authentication failed")).on(" status", current, nil), true, false},
		{"no psql at all", newScript().on(" status", current, nil), true, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := Config{UKARDir: t.TempDir()}
			if tc.withMigrate {
				cfg.UKARDir = stubMigrateUKARDir(t)
			}

			d := postgresDep(t, cfg, tc.r)

			if d.Installed != tc.wantInstalled || d.Selected == tc.wantInstalled {
				t.Fatalf("Installed=%v Selected=%v, want Installed=%v and Selected=%v (a re-run must re-bootstrap anything unhealthy)",
					d.Installed, d.Selected, tc.wantInstalled, !tc.wantInstalled)
			}
		})
	}
}

func TestResolveMacServerFormula_PicksLowestSupportedMajorFromPgvector(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		err  error
		want string
	}{
		{
			name: "deps 18 and 19 picks 18",
			raw:  `{"formulae":[{"dependencies":["postgresql@19","postgresql@18"]}]}`,
			want: "postgresql@18",
		},
		{
			name: "build_dependencies 19 and 20 picks 19",
			raw:  `{"formulae":[{"dependencies":[],"build_dependencies":["postgresql@20","postgresql@19"]}]}`,
			want: "postgresql@19",
		},
		{
			name: "error falls back to 18",
			err:  errors.New("brew unavailable"),
			want: "postgresql@18",
		},
		{
			name: "empty formulae falls back to 18",
			raw:  `{"formulae":[]}`,
			want: "postgresql@18",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			withBrewPgvectorInfo(t, func() (string, error) { return tc.raw, tc.err })
			if got := resolveMacServerFormula(); got != tc.want {
				t.Fatalf("resolveMacServerFormula() = %q, want %q", got, tc.want)
			}
		})
	}
}
