# UKAR-Core Setup Guide

> The `ukar-install` TUI wizard (see `docs/Install.md`) completes all database setup automatically.
> It detects, installs, and configures PostgreSQL 16 and `pgvector`.
> Use this guide only for manual setup, debugging, or custom environments.

This guide covers cross-platform setup for `ukar-core`.
The only external dependency is PostgreSQL 16 with the `pgvector` extension.

---

## macOS

### 1. Install PostgreSQL 16

```bash
brew install postgresql@16
```

Add PostgreSQL 16 to `PATH` in `~/.zshrc` or `~/.bash_profile`:

```bash
export PATH="/opt/homebrew/opt/postgresql@16/bin:$PATH"
```

### 2. Install pgvector

```bash
brew install pgvector
```

### 3. Start PostgreSQL

```bash
brew services start postgresql@16
```

To start on demand without auto-start at login:

```bash
/opt/homebrew/opt/postgresql@16/bin/postgres -D /opt/homebrew/var/postgresql@16
```

### 4. Build pgvector for PostgreSQL@16

Homebrew's `pgvector` package targets the latest PostgreSQL version.
For PostgreSQL 16, compile `pgvector` from source:

```bash
cd /tmp && git clone --depth=1 https://github.com/pgvector/pgvector.git pgvector-pg16
cd pgvector-pg16
make PG_CONFIG=/opt/homebrew/opt/postgresql@16/bin/pg_config
make install PG_CONFIG=/opt/homebrew/opt/postgresql@16/bin/pg_config
```

### 5. Create the `ukar` database role

```bash
createuser --createdb ukar
psql postgres -c "ALTER ROLE ukar SUPERUSER;"
```

### 6. Configure the connection string

```bash
export UKAR_PG_DSN="postgres://ukar:ukar@localhost:5432/ukar?sslmode=disable"
```

### 7. Bootstrap database (create database, pgvector, and migrations)

```bash
# Create user and database (run once)
createuser --createdb ukar
psql postgres -c "ALTER ROLE ukar SUPERUSER;"
createdb --owner=ukar ukar

# Apply migrations
bin/ukar-migrate up
# Or: make db-migrate
```

`ukar-migrate` is idempotent. It applies all pending migrations.

---

## Linux (Debian/Ubuntu)

### 1. Install PostgreSQL 16

```bash
sudo apt install -y postgresql-16 postgresql-16-pgvector
sudo systemctl enable --now postgresql
```

### 2. Configure the connection string

```bash
export UKAR_PG_DSN="postgres://ukar:ukar@localhost:5432/ukar?sslmode=disable"
```

If you use a custom user, create the `ukar` user first:

```bash
sudo -u postgres psql -c "CREATE USER ukar WITH PASSWORD 'ukar';"
```

### 3. Bootstrap database

```bash
sudo -u postgres createdb --owner=ukar ukar
bin/ukar-migrate up
```

---

## Linux (RHEL/Fedora)

### 1. Install PostgreSQL 16

```bash
sudo dnf install postgresql16-server postgresql16-contrib
sudo postgresql-16-setup --initdb
sudo systemctl enable --now postgresql-16
```

Install `pgvector`. Build from source if no package exists:

```bash
sudo dnf install git postgresql16-devel
git clone https://github.com/pgvector/pgvector.git
cd pgvector && make && sudo make install
```

---

## Windows

### 1. Install PostgreSQL 16

```powershell
winget install PostgreSQL.PostgreSQL.16
```

Or use the official installer: https://www.postgresql.org/download/windows/

The official Windows installer includes `pgvector` through Stack Builder.

### 2. Create database and enable pgvector

Run in PowerShell. Adjust the `psql` path if needed:

```powershell
& "C:\Program Files\PostgreSQL\16\bin\psql.exe" -U postgres -c "CREATE DATABASE ukar;"
& "C:\Program Files\PostgreSQL\16\bin\psql.exe" -U postgres -d ukar -c "CREATE EXTENSION IF NOT EXISTS vector;"
```

### 3. Configure the connection string

```powershell
$env:UKAR_PG_DSN = "host=localhost port=5432 dbname=ukar user=postgres password=<your-pg-password> sslmode=disable"
```

---

## Verify setup

```bash
psql "$UKAR_PG_DSN" -c "SELECT version(); SELECT * FROM pg_extension WHERE extname = 'vector';"
```

---

## Data persistence

PostgreSQL stores data on the native filesystem. You do not need a container.

| OS | Default data directory |
|---|---|
| macOS (Homebrew) | `/opt/homebrew/var/postgresql@16` |
| Linux (apt) | `/var/lib/postgresql/16/main` |
| Linux (dnf) | `/var/lib/pgsql/16/data` |
| Windows | `C:\Program Files\PostgreSQL\16\data` |

Data persists across service restarts, OS reboots, and minor binary upgrades.
Major version upgrades require `pg_upgrade`.

**Backup:**

```bash
pg_dump "$UKAR_PG_DSN" > ukar_backup_$(date +%Y%m%d).sql
```

---

## Migrating from UKAR

If you used the legacy UKAR plugin, `ukar-install` removes `ukar-*` entries from `~/.claude/settings.json`.
It makes a `.bak` backup during the "Purge UKAR" step.

```bash
# Automatic removal via TUI installer:
./bin/ukar-install

# Or check manually first:
grep "ukar-" ~/.claude/settings.json
```

Ukar does not automatically migrate UKAR SQLite data (`.ukar/ukar.db`).
Ukar uses PostgreSQL with a different schema.
Start with a clean database, or run the migration CLI manually:

```bash
# Preview first (writes no data)
go run ./cmd/ukar-migrate-ukar/... --dry-run

# Apply when ready
go run ./cmd/ukar-migrate-ukar/...
```

**Options:**

| Flag | Default | Description |
|---|---|---|
| `--dry-run` | `false` | Preview without writing |
| `--sqlite` | `.ukar/ukar.db` | Path to the UKAR SQLite database |
| `--workspace` | `UKAR` | Target `workspace_id` in PostgreSQL |

**Migrated tables:**

| UKAR (SQLite) | Ukar PostgreSQL |
|---|---|
| `epics` | `kb_epics` |
| `sprints` | `kb_sprints` |
| `cards` + `acceptance_criteria` + `gate_tasks` | `kb_cards` + `kb_criteria` + `kb_gates` |
| `depends_on` / `blocked_by` | `kb_dependencies` |
| `sessions` | `ctx_sessions` |
| `checkpoints` | `ctx_checkpoints` |
| `notes` | `ctx_notes` |

The migration is **idempotent**. You can run it again without creating duplicate data.

---

## Environment variables reference

| Variable | Required | Description |
|---|---|---|
| `UKAR_PG_DSN` | Yes | PostgreSQL connection string |
| `UKAR_API_TOKEN` | Yes (non-loopback) | Bearer token for HTTP API |
| `UKAR_ADDR` | No | Server bind address (default `127.0.0.1:6583`) |
| `VAULT_BASE_PATH` | No | Optional fallback path to the Obsidian vault root (v2.0.0 isolates vaults per workspace) |
| `UKAR_AGENTS_PATH` | No | Path to `ukar-agents.yaml` (default `ukar-agents.yaml`) |
| `OLLAMA_URL` | No | Ollama server URL for local inference |
