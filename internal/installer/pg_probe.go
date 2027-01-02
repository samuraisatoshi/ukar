package installer

import (
	"errors"
	"fmt"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/installer/i18n"
)

// pgPlatform decides which fix command an error prints; it is a parameter so tests can cover every OS on any host.
type pgPlatform struct {
	OS OS
	PM PkgManager
}

// pgvectorMissingError means the server answered but cannot provide the vector extension.
type pgvectorMissingError struct {
	message string
	major   string
	version string
}

func (e *pgvectorMissingError) Error() string { return e.message }

// pgUnreachableError means the probe could not query the server at all (down, auth, wrong role).
type pgUnreachableError struct{ cause error }

func (e *pgUnreachableError) Error() string {
	return fmt.Sprintf(i18n.T(i18n.KeyPgServerUnreachableTemplate), redactPasswords(e.cause.Error()))
}

func (e *pgUnreachableError) Unwrap() error { return e.cause }

// probeServerPgvector is stage (a): ask the server whether the vector extension is installable, before anything is created.
func probeServerPgvector(r Runner, t PgTarget, p pgPlatform) error {
	out, err := t.psqlAdmin(r, "postgres", "SELECT 1 FROM pg_available_extensions WHERE name = 'vector'")
	if err != nil {
		return &pgUnreachableError{cause: err}
	}
	switch strings.TrimSpace(out) {
	case "1":
		return nil
	case "":
		return t.pgvectorMissing(r, p)
	}
	return fmt.Errorf(i18n.T(i18n.KeyPgProbeUnexpectedTemplate), strings.TrimSpace(out))
}

// enablePgvector is stage (b): create the extension in the ukar database as the ukar role, before migrations run.
func enablePgvector(r Runner, t PgTarget, p pgPlatform) error {
	if _, err := t.psqlApp(r, "CREATE EXTENSION IF NOT EXISTS vector"); err != nil {
		version, extDir := t.serverVersion(r), t.extensionDir(r)
		fix := pgvectorFix(p, pgMajor(version))
		cause := redactPasswords(compactError(err.Error()))
		return &pgvectorMissingError{
			message: fmt.Sprintf(i18n.T(i18n.KeyPgvectorEnableFailedTemplate), pgAppDatabase, cause, version, extDir, fix),
			major:   pgMajor(version), version: version,
		}
	}
	return nil
}

func (t PgTarget) pgvectorMissing(r Runner, p pgPlatform) error {
	version, extDir := t.serverVersion(r), t.extensionDir(r)
	return &pgvectorMissingError{
		message: fmt.Sprintf(i18n.T(i18n.KeyPgvectorMissingTemplate), version, extDir, pgvectorFix(p, pgMajor(version))),
		major:   pgMajor(version), version: version,
	}
}

func (t PgTarget) serverVersion(r Runner) string {
	out, err := t.psqlAdmin(r, "postgres", "SHOW server_version")
	if err != nil || strings.TrimSpace(out) == "" {
		return i18n.T(i18n.KeyPgUnknownValue)
	}
	return strings.TrimSpace(out)
}

// extensionDir asks the server first (the pg_config on PATH may belong to another major), then the bin-dir pg_config.
func (t PgTarget) extensionDir(r Runner) string {
	if out, err := t.psqlAdmin(r, "postgres", "SELECT setting FROM pg_config WHERE name = 'SHAREDIR'"); err == nil && strings.TrimSpace(out) != "" {
		return joinExtensionDir(strings.TrimSpace(out))
	}
	if out, err := r.Run(t.tool("pg_config"), "--sharedir"); err == nil && strings.TrimSpace(out) != "" {
		return joinExtensionDir(strings.TrimSpace(out))
	}
	return i18n.T(i18n.KeyPgUnknownValue)
}

func joinExtensionDir(shareDir string) string {
	sep := "/"
	if strings.Contains(shareDir, `\`) {
		sep = `\`
	}
	return strings.TrimRight(shareDir, `/\`) + sep + "extension"
}

// pgvectorFix is the OS-specific command that makes pgvector available to a server of the given major version.
func pgvectorFix(p pgPlatform, major string) string {
	if major == "" {
		major = "<major>"
	}
	switch p.OS {
	case OSMacOS:
		return i18n.T(i18n.KeyPgvectorFixMacOS)
	case OSWindows:
		return i18n.T(i18n.KeyPgvectorFixWindows)
	case OSLinux:
		switch p.PM {
		case PkgApt:
			return fmt.Sprintf(i18n.T(i18n.KeyPgvectorFixAptTemplate), major)
		case PkgDnf:
			return fmt.Sprintf(i18n.T(i18n.KeyPgvectorFixDnfTemplate), major)
		case PkgPacman:
			return i18n.T(i18n.KeyPgvectorFixPacman)
		}
	}
	return fmt.Sprintf(i18n.T(i18n.KeyPgvectorFixGenericTemplate), major)
}

// asPgvectorMissing unwraps the typed probe error, if err is one.
func asPgvectorMissing(err error) (*pgvectorMissingError, bool) {
	var missing *pgvectorMissingError
	if errors.As(err, &missing) {
		return missing, true
	}
	return nil, false
}
