# UKAR-Core Setup Guide

> The `ukar-install` TUI wizard (see [`INSTALL.md`](INSTALL.md) and [`docs/Install.md`](docs/Install.md)) completes database setup automatically.
> It detects, installs, and configures PostgreSQL 16 and `pgvector`.
> You can also skip local PostgreSQL and use a BYO remote database (`ukar-cli db presets`).
> Use this guide only for manual local PostgreSQL setup, debugging, or custom environments.

The only external database dependency is PostgreSQL 16 with the `pgvector` extension.

---

## macOS

### 1. Install PostgreSQL 16

```bash
brew install postgresql@16
export PATH="/opt/homebrew/opt/postgresql@16/bin:$PATH"
```

### 2. Install pgvector

```bash
brew install pgvector
brew services start postgresql@16
```

If Homebrew's `pgvector` targets a newer PostgreSQL major version, compile `pgvector` against `postgresql@16`:

```bash
cd /tmp && git clone --depth=1 https://github.com/pgvector/pgvector.git pgvector-pg16
cd pgvector-pg16
make PG_CONFIG=/opt/homebrew/opt/postgresql@16/bin/pg_config
make install PG_CONFIG=/opt/homebrew/opt/postgresql@16/bin/pg_config
```

### 3. Create the `ukar` database role and apply migrations

```bash
createuser --createdb ukar
psql postgres -c "ALTER ROLE ukar SUPERUSER;"
createdb --owner=ukar ukar

export UKAR_PG_DSN="postgres://ukar:ukar@localhost:5432/ukar?sslmode=disable"
ukar-migrate up
# If not on PATH: ~/.ukar/install/bin/ukar-migrate up
```

`ukar-migrate` is idempotent. It applies all pending migrations.

---

## Linux (Debian/Ubuntu)

```bash
sudo apt install -y postgresql-16 postgresql-16-pgvector
sudo systemctl enable --now postgresql
sudo -u postgres psql -c "CREATE USER ukar WITH PASSWORD 'ukar';"
sudo -u postgres createdb --owner=ukar ukar

export UKAR_PG_DSN="postgres://ukar:ukar@localhost:5432/ukar?sslmode=disable"
~/.ukar/install/bin/ukar-migrate up
```

---

## Linux (RHEL/Fedora)

```bash
sudo dnf install postgresql16-server postgresql16-contrib
sudo postgresql-16-setup --initdb
sudo systemctl enable --now postgresql-16
```

Install `pgvector` from packages or build from source against `postgresql16-devel`.

---

## Windows

```powershell
winget install PostgreSQL.PostgreSQL.16
& "C:\Program Files\PostgreSQL\16\bin\psql.exe" -U postgres -c "CREATE DATABASE ukar;"
& "C:\Program Files\PostgreSQL\16\bin\psql.exe" -U postgres -d ukar -c "CREATE EXTENSION IF NOT EXISTS vector;"
$env:UKAR_PG_DSN = "host=localhost port=5432 dbname=ukar user=postgres password=<your-pg-password> sslmode=disable"
& "$env:USERPROFILE\.ukar\install\bin\ukar-migrate.exe" up
```

---

## Verify setup

```bash
psql "$UKAR_PG_DSN" -c "SELECT version(); SELECT * FROM pg_extension WHERE extname = 'vector';"
```

---

## Data persistence

| OS | Default data directory |
|---|---|
| macOS (Homebrew) | `/opt/homebrew/var/postgresql@16` |
| Linux (apt) | `/var/lib/postgresql/16/main` |
| Linux (dnf) | `/var/lib/pgsql/16/data` |
| Windows | `C:\Program Files\PostgreSQL\16\data` |

Backup:

```bash
pg_dump "$UKAR_PG_DSN" > ukar_backup_$(date +%Y%m%d).sql
```

---

## Migrating from legacy UKAR SQLite (contributors / source only)

`ukar-install` removes legacy `ukar-*` entries from `~/.claude/settings.json` with a `.bak` backup.
Ukar uses PostgreSQL instead of `.ukar/ukar.db`.
Legacy SQLite migration is source-only and optional for contributors working from a checkout:

```bash
go run ./cmd/ukar-migrate-ukar/... --dry-run
go run ./cmd/ukar-migrate-ukar/...
```

---

## Environment variables reference

| Variable | Required | Description |
|---|---|---|
| `UKAR_PG_DSN` | Yes | PostgreSQL connection string |
| `UKAR_API_TOKEN` | Yes (non-loopback) | Bearer token for HTTP API |
| `UKAR_ADDR` | No | Server bind address (default `127.0.0.1:6583`) |
| `VAULT_BASE_PATH` | No | Optional fallback path to the Obsidian vault root |
| `UKAR_AGENTS_PATH` | No | Path to `ukar-agents.yaml` (default `ukar-agents.yaml`) |
| `OLLAMA_URL` | No | Ollama server URL for local inference (optional) |
