#!/usr/bin/env bash
# Shared PostgreSQL bootstrap for scripts/install-macos.sh and scripts/install-linux.sh.
# Sourced, never executed; the caller defines log/ok/warn/die. Same contract as the Go wizard.

# The role, password, database and DSN are defined here and nowhere else.
PGB_ROLE="ukar"
PGB_PASSWORD="ukar"
PGB_DB="ukar"
PGB_PORT="5432"
PGB_DSN="postgres://${PGB_ROLE}:${PGB_PASSWORD}@localhost:${PGB_PORT}/${PGB_DB}?sslmode=disable"
PGB_DSN_MASKED="postgres://${PGB_ROLE}:[MASKED]@localhost:${PGB_PORT}/${PGB_DB}?sslmode=disable"
PGB_BIN_DIR=""
PGB_ADMIN_USER=""
PGB_CONN_ARGS=""
PGB_FIX_KIND=""
PGB_OUT=""
PGB_ERR=""
PGB_MAJOR=""

# pgb_use_linux PKG_MGR — admin is the postgres OS user over the local socket.
pgb_use_linux() {
  PGB_ADMIN_USER="postgres"
  PGB_CONN_ARGS=""
  PGB_FIX_KIND="$1"
}

# pgb_use_macos BIN_DIR — admin is the current user (Homebrew trust auth) over localhost.
pgb_use_macos() {
  PGB_ADMIN_USER=""
  PGB_CONN_ARGS="-h localhost -p ${PGB_PORT}"
  PGB_FIX_KIND="brew"
  PGB_BIN_DIR="$1"
}

# pgb_run BIN ARGS... — run a PostgreSQL client binary as the cluster admin.
pgb_run() {
  local bin="$1"
  shift
  [[ -z "${PGB_BIN_DIR}" ]] || bin="${PGB_BIN_DIR}/${bin}"
  if [[ -n "${PGB_ADMIN_USER}" ]]; then
    (cd / && sudo -u "${PGB_ADMIN_USER}" "${bin}" "$@")
  else
    "${bin}" "$@"
  fi
}

# pgb__exec DB SQL — sets PGB_OUT/PGB_ERR and returns psql's exit status.
pgb__exec() {
  local tmp rc=0
  tmp="$(mktemp)"
  # shellcheck disable=SC2086
  PGB_OUT="$(pgb_run psql -X -At -v ON_ERROR_STOP=1 ${PGB_CONN_ARGS} -d "$1" -c "$2" 2>"${tmp}")" || rc=$?
  PGB_ERR="$(tr '\n' ' ' < "${tmp}")"
  rm -f "${tmp}"
  return "${rc}"
}

# pgb_q DB SQL — result in PGB_OUT; a failed connection or statement is fatal, never "no result".
pgb_q() {
  local shown
  shown="$(printf '%s' "$2" | sed -e "s/PASSWORD '[^']*'/PASSWORD '[MASKED]'/")"
  pgb__exec "$@" || die "psql failed on database '$1': ${PGB_ERR:-no output} (statement: ${shown})"
}

# pgb_try_q DB SQL — diagnostics only: PGB_OUT is empty when the statement fails.
pgb_try_q() {
  pgb__exec "$@" || PGB_OUT=""
}

# pgb_wait_ready SECONDS — bounded wait for the server to accept connections.
pgb_wait_ready() {
  local i max="$1"
  for ((i = 0; i < max; i++)); do
    # shellcheck disable=SC2086
    if pgb_run pg_isready -q ${PGB_CONN_ARGS} 2>/dev/null; then return 0; fi
    sleep 1
  done
  die "PostgreSQL is not accepting connections after ${max}s (start the server, then re-run)"
}

# pgb_probe_vector — server-level: 0 when the server offers the vector extension, 1 when it does not.
pgb_probe_vector() {
  pgb_q postgres "SELECT 1 FROM pg_available_extensions WHERE name = 'vector'"
  [[ "${PGB_OUT}" == "1" ]]
}

# pgb_fix_lines — the OS-specific commands that make pgvector available (needs PGB_MAJOR on Linux).
pgb_fix_lines() {
  case "${PGB_FIX_KIND}" in
    brew)   printf '%s\n' "brew install postgresql@17 pgvector" "brew services start postgresql@17" ;;
    apt)    printf 'sudo apt install postgresql-%s-pgvector\n' "${PGB_MAJOR}" ;;
    dnf)    printf 'sudo dnf install pgvector_%s\n' "${PGB_MAJOR}" ;;
    pacman) printf '%s\n' "sudo pacman -S pgvector" ;;
    *)      printf '%s\n' "install the pgvector package built for PostgreSQL ${PGB_MAJOR}" ;;
  esac
}

# pgb_report_missing_vector — prints server version, extension dir and the fix, then stops the install.
pgb_report_missing_vector() {
  local version dir line first=1
  pgb_q postgres "SHOW server_version"
  version="${PGB_OUT}"
  pgb_q postgres "SHOW server_version_num"
  PGB_MAJOR=$((PGB_OUT / 10000))
  pgb_try_q postgres "SELECT setting FROM pg_config WHERE name = 'SHAREDIR'"
  dir="${PGB_OUT:+${PGB_OUT}/extension}"
  if [[ -z "${dir}" ]]; then
    pgb_run pg_config --sharedir > /dev/null 2>&1 && dir="$(pgb_run pg_config --sharedir)/extension"
  fi
  {
    printf '\033[0;31m[error]\033[0m pgvector (extension "vector") is not available to the PostgreSQL server on port %s.\n' "${PGB_PORT}"
    printf '  server version : %s\n' "${version}"
    printf '  extension dir  : %s\n' "${dir:-unknown (pg_config unavailable)}"
    while IFS= read -r line; do
      if [[ "${first}" == "1" ]]; then printf '  fix            : %s\n' "${line}"; first=0; else printf '                   %s\n' "${line}"; fi
    done <<< "$(pgb_fix_lines)"
    if [[ "${PGB_FIX_KIND}" == "brew" ]]; then
      printf '  note           : Homebrew pgvector supports only postgresql@17 and @18; if this server is an older\n'
      printf '                   Homebrew postgresql, stop it first (brew services stop postgresql@%s), then re-run.\n' "${PGB_MAJOR}"
    fi
    printf '  nothing was created: no role, no database.\n'
  } >&2
  exit 1
}

# pgb_ensure_role — create the role with its password, or reset the password of an existing one.
pgb_ensure_role() {
  pgb_q postgres "SELECT 1 FROM pg_roles WHERE rolname = '${PGB_ROLE}'"
  if [[ "${PGB_OUT}" == "1" ]]; then
    log "Role ${PGB_ROLE} exists: resetting its password to the default DSN password"
    pgb_q postgres "ALTER ROLE ${PGB_ROLE} WITH PASSWORD '${PGB_PASSWORD}'"
  else
    log "Creating role ${PGB_ROLE}"
    pgb_q postgres "CREATE ROLE ${PGB_ROLE} WITH SUPERUSER LOGIN PASSWORD '${PGB_PASSWORD}'"
  fi
}

# pgb_ensure_database — create the database owned by the role when it is missing.
pgb_ensure_database() {
  pgb_q postgres "SELECT 1 FROM pg_database WHERE datname = '${PGB_DB}'"
  if [[ "${PGB_OUT}" == "1" ]]; then
    log "Database ${PGB_DB} exists"
  else
    log "Creating database ${PGB_DB}"
    pgb_q postgres "CREATE DATABASE ${PGB_DB} OWNER ${PGB_ROLE}"
  fi
}

# pgb_ensure_extension — enable pgvector in the UKAR database and confirm it is there.
pgb_ensure_extension() {
  pgb_q "${PGB_DB}" "CREATE EXTENSION IF NOT EXISTS vector"
  pgb_q "${PGB_DB}" "SELECT extversion FROM pg_extension WHERE extname = 'vector'"
  [[ -n "${PGB_OUT}" ]] || die "pgvector is not enabled in database ${PGB_DB} after CREATE EXTENSION"
  ok "pgvector ${PGB_OUT} enabled in database ${PGB_DB}"
}

# pgb_verify_status BIN — read-only: the database must be clean, known and at the latest version.
pgb_verify_status() {
  local line re
  re='^version=([0-9]+|none)[[:space:]]+dirty=(true|false)[[:space:]]+latest=([0-9]+)[[:space:]]+known=(true|false)[[:space:]]*$'
  line="$(UKAR_PG_DSN="${PGB_DSN}" "$1" status)" || die "ukar-migrate status failed (see its error above)"
  [[ "${line}" =~ ${re} ]] || die "ukar-migrate status output is unreadable: '${line}'"
  [[ "${BASH_REMATCH[2]}" == "false" ]] || die "the database is dirty (a migration failed midway): ${line}"
  [[ "${BASH_REMATCH[4]}" == "true" ]] || die "the applied version is unknown to this ukar-migrate: ${line}"
  [[ "${BASH_REMATCH[1]}" != "none" ]] || die "no migration is applied: ${line}"
  [[ "${BASH_REMATCH[1]}" -eq "${BASH_REMATCH[3]}" ]] || die "the database is not at the latest migration: ${line}"
  ok "Migrations verified (${line})"
}

# pgb_migrate BIN — apply every pending migration with UKAR_PG_DSN, then verify.
pgb_migrate() {
  if [[ ! -x "$1" ]]; then
    warn "$1 not found: migrations were NOT applied. Run ukar-migrate up with UKAR_PG_DSN='${PGB_DSN_MASKED}' (the default password)"
    return 0
  fi
  log "Running database migrations..."
  UKAR_PG_DSN="${PGB_DSN}" "$1" up || die "ukar-migrate up failed (see its error above)"
  pgb_verify_status "$1"
}

# pgb_bootstrap MIGRATE_BIN — probe, then role, database, extension, migrations, verification.
pgb_bootstrap() {
  pgb_wait_ready 60
  if ! pgb_probe_vector; then pgb_report_missing_vector; fi
  ok "pgvector is available to the PostgreSQL server"
  pgb_ensure_role
  pgb_ensure_database
  pgb_ensure_extension
  pgb_migrate "$1"
}

# pgb_port_open — true when something accepts TCP connections on the DSN port.
pgb_port_open() {
  (exec 3<>"/dev/tcp/127.0.0.1/${PGB_PORT}") 2>/dev/null
}

# pgb_macos_client_dir — prints a bin dir holding psql and pg_isready (Homebrew prefixes, then PATH).
pgb_macos_client_dir() {
  local formula prefix found
  for formula in postgresql@17 postgresql@18 postgresql@16 postgresql; do
    prefix="$(brew --prefix "${formula}" 2>/dev/null || true)"
    if [[ -n "${prefix}" && -x "${prefix}/bin/psql" && -x "${prefix}/bin/pg_isready" ]]; then
      printf '%s' "${prefix}/bin"
      return 0
    fi
  done
  found="$(command -v psql 2>/dev/null || true)"
  if [[ -n "${found}" && -x "$(dirname "${found}")/pg_isready" ]]; then
    printf '%s' "$(dirname "${found}")"
    return 0
  fi
  return 1
}

# pgb_macos_ensure_server — reuse a server that passes the probe, else provision postgresql@17 + pgvector.
pgb_macos_ensure_server() {
  local dir
  pgb_use_macos ""
  if pgb_port_open; then
    dir="$(pgb_macos_client_dir || true)"
    [[ -n "${dir}" ]] || die "Something listens on localhost:${PGB_PORT} but no psql was found to inspect it. Run: brew install postgresql@17 (client tools), or stop that server, then re-run."
    pgb_use_macos "${dir}"
    pgb_wait_ready 10
    if pgb_probe_vector; then
      pgb_q postgres "SHOW server_version"
      ok "Reusing the PostgreSQL ${PGB_OUT} already serving port ${PGB_PORT} (pgvector available)"
      return 0
    fi
    log "A PostgreSQL server already holds port ${PGB_PORT} and has no pgvector"
    pgb_report_missing_vector
  fi
  log "No PostgreSQL on port ${PGB_PORT}: provisioning postgresql@17 + pgvector (Homebrew pgvector supports only @17/@18)"
  brew list postgresql@17 &>/dev/null || brew install postgresql@17
  brew list pgvector &>/dev/null || brew install pgvector
  brew services start postgresql@17 || die "brew services start postgresql@17 failed"
  dir="$(brew --prefix postgresql@17)/bin"
  [[ -x "${dir}/psql" && -x "${dir}/pg_isready" ]] || die "postgresql@17 client tools not found in ${dir}"
  pgb_use_macos "${dir}"
  pgb_wait_ready 60
}