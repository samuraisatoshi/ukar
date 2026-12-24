package installer

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// The single source of the ukar role, database and password: ~/.ukar/env, role creation and migrations all derive from these.
const (
	pgAppRole               = "ukar"
	pgAppPassword           = "ukar"
	pgAppDatabase           = "ukar"
	pgDefaultHost           = "localhost"
	pgDefaultPort           = "5432"
	pgConnectTimeoutSeconds = "5"
)

// defaultPgDSN is the one DSN the installer writes (env.go), migrates with and verifies against.
var defaultPgDSN = pgDSNFor(pgDefaultHost, pgDefaultPort)

func pgDSNFor(host, port string) string {
	return "postgres://" + pgAppRole + ":" + pgAppPassword + "@" + host + ":" + port + "/" + pgAppDatabase + "?sslmode=disable"
}

// PgTarget is the server the bootstrap talks to; empty fields mean libpq defaults (local socket, OS user).
type PgTarget struct {
	BinDir        string
	Host          string
	Port          string
	AdminUser     string
	AdminPassword string
}

func (t PgTarget) tool(name string) string {
	if DetectOS() == OSWindows {
		name += ".exe"
	}
	if t.BinDir == "" {
		return name
	}
	return filepath.Join(t.BinDir, name)
}

func orDefault(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

// appDSN is the DSN ukar-core and ukar-migrate use against this target.
func (t PgTarget) appDSN() string {
	return pgDSNFor(orDefault(t.Host, pgDefaultHost), orDefault(t.Port, pgDefaultPort))
}

func (t PgTarget) adminArgs(db string) []string {
	var args []string
	if t.Host != "" {
		args = append(args, "-h", t.Host)
	}
	if t.Port != "" {
		args = append(args, "-p", t.Port)
	}
	if t.AdminUser != "" {
		args = append(args, "-U", t.AdminUser)
	}
	return append(args, "-d", db)
}

func (t PgTarget) appArgs() []string {
	return []string{"-h", orDefault(t.Host, pgDefaultHost), "-p", orDefault(t.Port, pgDefaultPort), "-U", pgAppRole, "-d", pgAppDatabase}
}

// psqlAdmin runs one statement as the maintenance superuser; passwords travel in PGPASSWORD, never argv.
func (t PgTarget) psqlAdmin(r Runner, db, sql string) (string, error) {
	return t.runPsql(r, t.adminArgs(db), t.AdminPassword, sql)
}

// psqlApp runs one statement as the ukar role over TCP, the same path ukar-core takes.
func (t PgTarget) psqlApp(r Runner, sql string) (string, error) {
	return t.runPsql(r, t.appArgs(), pgAppPassword, sql)
}

func (t PgTarget) runPsql(r Runner, conn []string, password, sql string) (string, error) {
	args := append([]string{"-X", "-q", "-v", "ON_ERROR_STOP=1", "-tA"}, conn...)
	args = append(args, "-c", sql)
	restore := scopedEnv(map[string]string{"PGPASSWORD": password, "PGCONNECT_TIMEOUT": pgConnectTimeoutSeconds})
	defer restore()
	return r.Run(t.tool("psql"), args...)
}

func (t PgTarget) readyArgs() []string {
	return []string{"-h", orDefault(t.Host, pgDefaultHost), "-p", orDefault(t.Port, pgDefaultPort), "-t", "2"}
}

// readyCode is pg_isready's exit code: 0 accepting, 1 rejecting (starting), 2 no response, 3 bad parameters.
func (t PgTarget) readyCode(r Runner) (int, error) {
	_, err := r.Run(t.tool("pg_isready"), t.readyArgs()...)
	if err == nil {
		return 0, nil
	}
	var coded interface{ ExitCode() int }
	if errors.As(err, &coded) {
		return coded.ExitCode(), nil
	}
	return -1, fmt.Errorf("pg_isready: %w", err)
}

// scopedEnv sets each non-empty pair for the caller's duration and returns the restore func.
func scopedEnv(pairs map[string]string) (restore func()) {
	type saved struct {
		key, val string
		wasSet   bool
	}
	var prior []saved
	for k, v := range pairs {
		if v == "" {
			continue
		}
		old, ok := os.LookupEnv(k)
		prior = append(prior, saved{k, old, ok})
		_ = os.Setenv(k, v)
	}
	return func() {
		for _, p := range prior {
			if p.wasSet {
				_ = os.Setenv(p.key, p.val)
			} else {
				_ = os.Unsetenv(p.key)
			}
		}
	}
}

var passwordLiteral = regexp.MustCompile(`(?i)(PASSWORD\s+)'[^']*'`)

// redactPasswords masks SQL password literals that a Runner error may echo from argv.
func redactPasswords(s string) string {
	return passwordLiteral.ReplaceAllString(s, "${1}'[MASKED]'")
}

// pgMajor extracts the major version from SHOW server_version output such as "16.4 (Debian 16.4-1)".
func pgMajor(version string) string {
	fields := strings.Fields(version)
	if len(fields) == 0 {
		return ""
	}
	major, _, _ := strings.Cut(fields[0], ".")
	if _, err := strconv.Atoi(major); err != nil {
		return ""
	}
	return major
}
