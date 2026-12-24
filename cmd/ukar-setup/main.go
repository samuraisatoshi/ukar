// Command ukar-setup bootstraps the UKAR Postgres database idempotently.
// It creates the database, enables the pgvector extension, and runs all
// migrations. Safe to run on first install and on subsequent runs.
//
// Usage:
//
//	go run ./cmd/ukar-setup/...
//
// Configuration:
//
//	UKAR_PG_DSN — Postgres connection string (default: postgres://ukar:ukar@localhost:5432/ukar?sslmode=disable)
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"regexp"

	"github.com/jackc/pgx/v5"

	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))
	cfg := postgres.ConfigFromEnv()

	if err := run(cfg.DSN, logger); err != nil {
		logger.Error("ukar-setup failed", "err", err)
		os.Exit(1)
	}
	logger.Info("ukar-setup: database ready")
}

func run(dsn string, logger *slog.Logger) error {
	ctx := context.Background()

	// Parse the DSN to extract database name and build server DSN.
	connCfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		return fmt.Errorf("parse DSN: %w", err)
	}
	targetDB := connCfg.Database
	if targetDB == "" {
		targetDB = "ukar"
		connCfg.Database = targetDB
	}

	// Step 1: CREATE DATABASE (connect to admin DB "postgres").
	connCfg.Database = "postgres"
	adminConn, err := pgx.ConnectConfig(ctx, connCfg)
	if err != nil {
		return fmt.Errorf("connect to postgres server: %w (check that PostgreSQL is running)", err)
	}
	defer adminConn.Close(ctx)

	if err := createDatabaseIfNotExists(ctx, adminConn, targetDB, logger); err != nil {
		return err
	}
	adminConn.Close(ctx)

	// Step 2: Enable pgvector extension in the target database.
	connCfg.Database = targetDB
	targetConn, err := pgx.ConnectConfig(ctx, connCfg)
	if err != nil {
		return fmt.Errorf("connect to %q: %w", targetDB, err)
	}
	defer targetConn.Close(ctx)

	if _, err := targetConn.Exec(ctx, "CREATE EXTENSION IF NOT EXISTS vector"); err != nil {
		return fmt.Errorf("create pgvector extension: %w (install pgvector: brew install pgvector)", err)
	}
	logger.Info("ukar-setup: pgvector extension ready", "db", targetDB)
	targetConn.Close(ctx)

	// Step 3: Run golang-migrate UP (idempotent — no-op if already current).
	logger.Info("ukar-setup: running migrations", "db", targetDB, "dsn", maskDSN(dsn))
	if err := postgres.RunMigrations(dsn); err != nil {
		return fmt.Errorf("migrations: %w", err)
	}
	logger.Info("ukar-setup: migrations applied", "db", targetDB)
	return nil
}

func createDatabaseIfNotExists(ctx context.Context, conn *pgx.Conn, dbName string, logger *slog.Logger) error {
	var exists bool
	err := conn.QueryRow(ctx,
		"SELECT EXISTS(SELECT 1 FROM pg_database WHERE datname = $1)", dbName,
	).Scan(&exists)
	if err != nil {
		return fmt.Errorf("check database existence: %w", err)
	}
	if exists {
		logger.Info("ukar-setup: database already exists", "db", dbName)
		return nil
	}
	// pgx.Identifier.Sanitize() produces a properly quoted SQL identifier —
	// safe against injection even with unusual DB names.
	_, err = conn.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{dbName}.Sanitize())
	if err != nil {
		return fmt.Errorf("create database %q: %w", dbName, err)
	}
	logger.Info("ukar-setup: database created", "db", dbName)
	return nil
}

// maskDSN replaces password values in the DSN before logging or error messages.
var dsnPasswordRE = regexp.MustCompile(`(://[^:]+:)[^@]+(@)`)

func maskDSN(dsn string) string {
	return dsnPasswordRE.ReplaceAllString(dsn, "${1}***${2}")
}
