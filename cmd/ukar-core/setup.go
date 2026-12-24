// Package main — setup subcommand for ukar-core.
// Runs the interactive first-run wizard: ADO PAT -> OS keychain, Postgres DSN ->
// ~/.ukar/config.yaml, migrations. All inputs are validated before persisting.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/term"
	"gopkg.in/yaml.v3"

	domain "github.com/samuraisatoshi/ukar/internal/domain/azurecred"
	azurecredinfra "github.com/samuraisatoshi/ukar/internal/infra/azurecred"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

// globalConfig is the wire format for ~/.ukar/config.yaml written by setup.
// Fields here are bootstrap-only; project-local config lives in config/ukar.yaml.
type globalConfig struct {
	PostgresDSN string `yaml:"postgres_dsn,omitempty"`
	AzureOrg    string `yaml:"azure_org,omitempty"`
}

// globalConfigPath returns ~/.ukar/config.yaml.
func globalConfigPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("home directory unavailable: %w", err)
	}
	return filepath.Join(home, ".ukar", "config.yaml"), nil
}

// loadGlobalConfig reads ~/.ukar/config.yaml; returns zero value when absent.
func loadGlobalConfig() (globalConfig, error) {
	path, err := globalConfigPath()
	if err != nil {
		return globalConfig{}, err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return globalConfig{}, nil
	}
	if err != nil {
		return globalConfig{}, fmt.Errorf("read %s: %w", path, err)
	}
	var cfg globalConfig
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return globalConfig{}, fmt.Errorf("parse %s: %w", path, err)
	}
	return cfg, nil
}

// saveGlobalConfig writes cfg to ~/.ukar/config.yaml (0600 — user-only).
func saveGlobalConfig(cfg globalConfig) error {
	path, err := globalConfigPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("mkdir: %w", err)
	}
	data, err := yaml.Marshal(cfg)
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

// bootstrapGlobalConfig applies ~/.ukar/config.yaml to the process environment
// for any key not already set via the caller's environment.
// Called at server startup so the wizard-written config takes effect
// without requiring the user to export env vars manually.
func bootstrapGlobalConfig() {
	cfg, err := loadGlobalConfig()
	if err != nil || cfg.PostgresDSN == "" {
		return
	}
	if os.Getenv("UKAR_PG_DSN") == "" {
		_ = os.Setenv("UKAR_PG_DSN", cfg.PostgresDSN)
	}
}

// runSetup runs the interactive first-run wizard and returns an OS exit code.
func runSetup() int {
	fmt.Println("UKAR Setup Wizard")
	fmt.Println("================")

	store, err := azurecredinfra.NewStore()
	if err != nil {
		fmt.Fprintf(os.Stderr, "fatal: credential store unavailable: %v\n", err)
		return 1
	}

	cfg, err := loadGlobalConfig()
	if err != nil {
		fmt.Fprintf(os.Stderr, "fatal: cannot read config: %v\n", err)
		return 1
	}

	// Detect existing full configuration and offer to skip.
	existingPAT := ""
	if cfg.AzureOrg != "" {
		existingPAT, _ = store.Get(domain.Account(domain.CredentialTypePAT, cfg.AzureOrg))
	}
	if cfg.AzureOrg != "" && existingPAT != "" && cfg.PostgresDSN != "" {
		fmt.Println("\nExisting configuration:")
		fmt.Printf("  Azure org  : %s\n", cfg.AzureOrg)
		fmt.Printf("  PAT        : %s (keychain)\n", domain.Mask(existingPAT))
		fmt.Printf("  Postgres   : %s\n", maskDSN(cfg.PostgresDSN))
		fmt.Print("\nConfiguration is complete. Re-run setup? (y/N): ")
		if !readYesNo() {
			fmt.Println("Setup skipped — existing configuration retained.")
			return 0
		}
	}

	// --- Azure org -------------------------------------------------------
	cfg.AzureOrg = promptDefault("Azure DevOps organization name", cfg.AzureOrg)
	if cfg.AzureOrg == "" {
		fmt.Fprintln(os.Stderr, "fatal: Azure organization is required")
		return 1
	}

	// --- PAT (stored in OS keychain — OWASP A07: no plaintext credential) ----
	fmt.Print("Azure DevOps PAT: ")
	pat, patErr := readPassword()
	if patErr != nil {
		// stdin is not a terminal (CI/pipe): fall back to plain readline.
		pat = readLine()
	}
	fmt.Println()
	pat = strings.TrimSpace(pat)
	if pat == "" {
		fmt.Fprintln(os.Stderr, "fatal: PAT is required")
		return 1
	}
	account := domain.Account(domain.CredentialTypePAT, cfg.AzureOrg)
	if err := store.Set(account, pat); err != nil {
		fmt.Fprintf(os.Stderr, "fatal: cannot store PAT in keychain: %v\n", err)
		return 1
	}
	fmt.Printf("  PAT stored -> OS keychain [ukar-core/%s]\n", account)

	// --- Postgres DSN ----------------------------------------------------
	defaultDSN := cfg.PostgresDSN
	if defaultDSN == "" {
		// #nosec G101 -- Local-dev fallback matching internal/installer defaultPgDSN; production uses UKAR_PG_DSN.
		defaultDSN = "postgres://ukar:ukar@localhost:5432/ukar?sslmode=disable"
	}
	dsnInput := promptDefault("Postgres DSN", defaultDSN)
	if dsnInput == "" {
		dsnInput = defaultDSN
	}

	// --- Test Postgres connection ----------------------------------------
	fmt.Print("Testing Postgres connection... ")
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	pool, connErr := postgres.NewPool(ctx, postgres.Config{DSN: dsnInput})
	if connErr != nil {
		fmt.Println("FAILED")
		fmt.Fprintf(os.Stderr, "fatal: cannot connect: %v\n", connErr)
		fmt.Fprintf(os.Stderr, "       DSN: %s\n", maskDSN(dsnInput))
		return 1
	}
	pool.Close()
	fmt.Println("OK")

	// --- Run migrations --------------------------------------------------
	fmt.Print("Running migrations... ")
	if err := postgres.RunMigrations(dsnInput); err != nil {
		fmt.Println("FAILED")
		fmt.Fprintf(os.Stderr, "fatal: migrations failed: %v\n", err)
		return 1
	}
	fmt.Println("OK")

	// --- Persist config --------------------------------------------------
	cfg.PostgresDSN = dsnInput
	if err := saveGlobalConfig(cfg); err != nil {
		fmt.Fprintf(os.Stderr, "fatal: cannot save config: %v\n", err)
		return 1
	}
	cfgPath, _ := globalConfigPath()
	fmt.Printf("Config saved -> %s\n", cfgPath)

	// Auto-register and start the OS service so ukar-core runs on login.
	fmt.Print("\nInstalling OS service... ")
	if code := serviceInstall(); code == 0 {
		fmt.Println("OK")
		_ = serviceStart()
	} else {
		fmt.Println("WARN: service install failed — run `ukar-core service install` manually")
	}

	fmt.Println("\nSetup complete. `ukar-core` will start automatically on login.")
	return 0
}

// promptDefault prints a [default] prompt and returns the trimmed input,
// or def when the user presses Enter without typing.
func promptDefault(label, def string) string {
	if def != "" {
		fmt.Printf("%s [%s]: ", label, def)
	} else {
		fmt.Printf("%s: ", label)
	}
	line := readLine()
	if line == "" {
		return def
	}
	return line
}

// readLine reads a trimmed line from stdin.
func readLine() string {
	buf := make([]byte, 4096)
	n, _ := os.Stdin.Read(buf)
	return strings.TrimSpace(string(buf[:n]))
}

// readPassword reads stdin without echoing characters.
// Returns an error when stdin is not a terminal (CI/pipe scenario).
func readPassword() (string, error) {
	raw, err := term.ReadPassword(int(syscall.Stdin))
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

// readYesNo reads stdin and returns true only for "y" or "Y".
func readYesNo() bool {
	buf := make([]byte, 8)
	n, _ := os.Stdin.Read(buf)
	return strings.ToLower(strings.TrimSpace(string(buf[:n]))) == "y"
}
