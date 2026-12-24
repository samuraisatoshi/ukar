package installer

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/samuraisatoshi/ukar/internal/installer/i18n"
)

// pgvectorWindowsURL is the pinned pgvector build for PostgreSQL 16 on Windows
// (same source install.ps1 used; version pinned deliberately).
const pgvectorWindowsURL = "https://github.com/pgvector/pgvector/releases/download/v0.8.0/pgvector-v0.8.0-pg16-windows-x86_64.zip"

// InstallPostgres provisions a pgvector-capable PostgreSQL, then creates the ukar role/database and runs migrations.
// It stops before changing anything when the server cannot provide pgvector (see bootstrapDatabase for the order).
func InstallPostgres(cfg Config, r Runner, pm PkgManager) (string, error) {
	p := pgPlatform{OS: DetectOS(), PM: pm}
	target, notes, err := prepareServer(r, pm, p)
	if err != nil {
		return strings.Join(notes, "; "), err
	}
	more, err := bootstrapDatabase(cfg, r, p, target)
	return strings.Join(append(notes, more...), "; "), err
}

// installPgvectorWindows downloads the pinned pgvector release zip and copies
// lib/ + share/ into the PostgreSQL installation directory.
func installPgvectorWindows(r Runner) error {
	pgBin := windowsPgBin()
	if pgBin == "" {
		return errors.New(i18n.T(i18n.KeyPgDirNotFoundWindows))
	}
	pgRoot := filepath.Dir(pgBin)
	if _, err := os.Stat(filepath.Join(pgRoot, "lib", "vector.dll")); err == nil {
		return nil // already installed
	}

	client := &http.Client{Timeout: 5 * time.Minute}
	resp, err := client.Get(pgvectorWindowsURL)
	if err != nil {
		return fmt.Errorf(i18n.T(i18n.KeyPgvectorDownloadErrTemplate), err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf(i18n.T(i18n.KeyPgvectorDownloadErrTemplate), fmt.Errorf("HTTP %d", resp.StatusCode))
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf(i18n.T(i18n.KeyPgvectorDownloadErrTemplate), err)
	}

	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return fmt.Errorf(i18n.T(i18n.KeyPgvectorZipOpenErrTemplate), err)
	}
	const maxPgvectorEntryBytes int64 = 64 << 20
	cleanRoot := filepath.Clean(pgRoot) + string(filepath.Separator)
	for _, f := range zr.File {
		rel := filepath.FromSlash(strings.TrimPrefix(f.Name, "pgvector/"))
		if f.FileInfo().IsDir() || rel == "" {
			continue
		}
		// Only lib/ and share/ payloads land inside the PostgreSQL root.
		if !strings.HasPrefix(rel, "lib"+string(filepath.Separator)) &&
			!strings.HasPrefix(rel, "share"+string(filepath.Separator)) {
			continue
		}
		if f.UncompressedSize64 > uint64(maxPgvectorEntryBytes) {
			return fmt.Errorf("pgvector entry %q exceeds maximum allowed size (%d bytes)", rel, maxPgvectorEntryBytes)
		}
		dst := filepath.Join(pgRoot, rel)
		if !strings.HasPrefix(filepath.Clean(dst), cleanRoot) {
			return fmt.Errorf("pgvector entry %q escapes PostgreSQL root", rel)
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
			return err
		}
		src, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.Create(dst)
		if err != nil {
			src.Close()
			return err
		}
		written, err := io.Copy(out, io.LimitReader(src, maxPgvectorEntryBytes+1))
		src.Close()
		out.Close()
		if err != nil {
			return fmt.Errorf(i18n.T(i18n.KeyPgvectorExtractErrTemplate), rel, err)
		}
		if written > maxPgvectorEntryBytes {
			_ = os.Remove(dst)
			return fmt.Errorf("pgvector entry %q exceeds maximum allowed size (%d bytes)", rel, maxPgvectorEntryBytes)
		}
	}
	return nil
}

// windowsPgBin resolves the newest PostgreSQL bin dir under Program Files.
func windowsPgBin() string {
	base := `C:\Program Files\PostgreSQL`
	entries, err := os.ReadDir(base)
	if err != nil {
		return ""
	}
	var versions []string
	for _, e := range entries {
		if e.IsDir() {
			versions = append(versions, e.Name())
		}
	}
	if len(versions) == 0 {
		return ""
	}
	sort.Strings(versions)
	return filepath.Join(base, versions[len(versions)-1], "bin")
}

func migrateBinaryName() string {
	if DetectOS() == OSWindows {
		return "ukar-migrate.exe"
	}
	return "ukar-migrate"
}
