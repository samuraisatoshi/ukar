package installer

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/installer/i18n"
)

// MigrationState is the parsed `ukar-migrate status` line:
// version=<n|none> dirty=<bool> latest=<n> known=<bool>
type MigrationState struct {
	Version int64
	Applied bool
	Dirty   bool
	Latest  int64
	Known   bool
}

// MigrationHealth classifies a MigrationState; the zero value is healthy.
type MigrationHealth int

const (
	MigrationHealthy MigrationHealth = iota
	MigrationDirty
	MigrationVersionUnknown
	MigrationBehind
)

// ParseMigrationStatus parses the single `version=` line of the status output.
// A missing, repeated, unknown or malformed key is an error, never a default.
func ParseMigrationStatus(out string) (MigrationState, error) {
	var statusLines []string
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "version=") {
			statusLines = append(statusLines, strings.TrimSpace(line))
		}
	}
	if len(statusLines) != 1 {
		return MigrationState{}, fmt.Errorf("ukar-migrate status: want exactly one version= line, got %d in %q", len(statusLines), firstLine(out))
	}

	fields := map[string]string{}
	for _, tok := range strings.Fields(statusLines[0]) {
		key, val, ok := strings.Cut(tok, "=")
		if _, dup := fields[key]; !ok || dup {
			return MigrationState{}, fmt.Errorf("ukar-migrate status: malformed or repeated token %q", tok)
		}
		fields[key] = val
	}
	if len(fields) != 4 {
		return MigrationState{}, fmt.Errorf("ukar-migrate status: want keys version, dirty, latest, known; got %q", statusLines[0])
	}
	return buildMigrationState(fields)
}

func buildMigrationState(fields map[string]string) (MigrationState, error) {
	var st MigrationState
	var err error
	if fields["version"] != "none" {
		st.Applied = true
		if st.Version, err = strconv.ParseInt(fields["version"], 10, 64); err != nil || st.Version < 0 {
			return MigrationState{}, fmt.Errorf("ukar-migrate status: invalid version %q", fields["version"])
		}
	}
	if st.Latest, err = strconv.ParseInt(fields["latest"], 10, 64); err != nil || st.Latest < 0 {
		return MigrationState{}, fmt.Errorf("ukar-migrate status: invalid latest %q", fields["latest"])
	}
	if st.Dirty, err = strconv.ParseBool(fields["dirty"]); err != nil {
		return MigrationState{}, fmt.Errorf("ukar-migrate status: invalid dirty %q", fields["dirty"])
	}
	if st.Known, err = strconv.ParseBool(fields["known"]); err != nil {
		return MigrationState{}, fmt.Errorf("ukar-migrate status: invalid known %q", fields["known"])
	}
	return st, nil
}

// Health reports the most severe condition: dirty, then a version with no
// migration file, then behind (including nothing applied), else healthy.
func (s MigrationState) Health() MigrationHealth {
	switch {
	case s.Dirty:
		return MigrationDirty
	case s.Applied && (!s.Known || s.Version > s.Latest):
		return MigrationVersionUnknown
	case !s.Applied || s.Version < s.Latest:
		return MigrationBehind
	}
	return MigrationHealthy
}

// CurrentLabel renders the applied version for messages ("none" when empty).
func (s MigrationState) CurrentLabel() string {
	if !s.Applied {
		return "none"
	}
	return strconv.FormatInt(s.Version, 10)
}

// checkMigrationHealth runs the read-only status probe; it returns the verify line when healthy,
// otherwise the problem that must fail verification (including a probe that could not run).
func checkMigrationHealth(cfg Config, r Runner) (ok, problem string) {
	if dsn := strings.TrimSpace(cfg.RemotePGDirectDSN); dsn != "" {
		return checkMigrationHealthDSN(cfg, r, dsn)
	}
	if dsn := strings.TrimSpace(cfg.RemotePGDSN); dsn != "" {
		return checkMigrationHealthDSN(cfg, r, dsn)
	}
	if cfg.SkipLocalPostgres || (cfg.DBProvider != "" && cfg.DBProvider != "local") {
		return i18n.T(i18n.KeyPgOK), ""
	}
	return checkMigrationHealthDSN(cfg, r, defaultPgDSN)
}

func checkMigrationHealthDSN(cfg Config, r Runner, dsn string) (ok, problem string) {
	prefix := i18n.T(i18n.KeyPgFatalPrefix)
	out, err := runMigrationsStatusDSN(cfg, r, dsn)
	if err != nil {
		return "", prefix + redactPasswords(compactError(err.Error()))
	}
	state, err := ParseMigrationStatus(out)
	if err != nil {
		return "", prefix + compactError(err.Error())
	}
	switch state.Health() {
	case MigrationDirty:
		return "", prefix + i18n.T(i18n.KeyPgMigrationDirtyWarn)
	case MigrationVersionUnknown:
		return "", prefix + fmt.Sprintf(i18n.T(i18n.KeyPgMigrationVersionUnknownWarnTemplate), state.CurrentLabel(), state.Latest)
	case MigrationBehind:
		return "", prefix + fmt.Sprintf(i18n.T(i18n.KeyPgMigrationBehindWarnTemplate), state.CurrentLabel(), state.Latest)
	}
	return i18n.T(i18n.KeyPgOK), ""
}

// compactError joins up to 3 non-empty trimmed lines so multi-line pgx errors keep their dial/auth cause.
func compactError(s string) string {
	var parts []string
	for _, line := range strings.Split(s, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		parts = append(parts, trimmed)
		if len(parts) == 3 {
			break
		}
	}
	if len(parts) == 0 {
		return strings.TrimSpace(s)
	}
	return strings.Join(parts, " — ")
}
