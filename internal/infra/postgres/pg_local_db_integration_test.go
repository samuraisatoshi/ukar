//go:build integration

package postgres_test

import (
	"context"
	"fmt"
	"net/url"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

// localDBBoot creates one new database for the test on the server of baseDSN, migrates it, and drops it at cleanup.
// It is the dmBoot path when the env var confTestDSNEnv is set and no container runtime runs.
func localDBBoot(t *testing.T, baseDSN string) *pgxpool.Pool {
	t.Helper()
	dsn := localDBCreate(t, baseDSN)
	if err := postgres.RunMigrations(dsn); err != nil {
		t.Fatalf("%s: run migrations: %v", confTestDSNEnv, err)
	}
	return localDBPool(t, dsn)
}

// localDBCreate creates one new empty database on the server of baseDSN, drops it at cleanup, and returns its DSN.
func localDBCreate(t *testing.T, baseDSN string) string {
	t.Helper()
	ctx := context.Background()
	admin, err := postgres.NewPool(ctx, postgres.Config{DSN: baseDSN})
	if err != nil {
		t.Fatalf("%s: connect: %v", confTestDSNEnv, err)
	}
	t.Cleanup(admin.Close)

	name := fmt.Sprintf("ukar_t_%d", time.Now().UnixNano())
	if _, err := admin.Exec(ctx, `CREATE DATABASE `+name); err != nil {
		t.Fatalf("%s: create database %s: %v", confTestDSNEnv, name, err)
	}
	t.Cleanup(func() {
		if _, err := admin.Exec(context.Background(), `DROP DATABASE IF EXISTS `+name+` WITH (FORCE)`); err != nil {
			t.Errorf("%s: drop database %s: %v", confTestDSNEnv, name, err)
		}
	})

	u, err := url.Parse(baseDSN)
	if err != nil {
		t.Fatalf("%s: parse dsn: %v", confTestDSNEnv, err)
	}
	u.Path = "/" + name
	return u.String()
}

// localDBPool opens a pool on dsn and closes it at cleanup.
func localDBPool(t *testing.T, dsn string) *pgxpool.Pool {
	t.Helper()
	pool, err := postgres.NewPool(context.Background(), postgres.Config{DSN: dsn})
	if err != nil {
		t.Fatalf("%s: new pool: %v", confTestDSNEnv, err)
	}
	t.Cleanup(pool.Close)
	return pool
}
