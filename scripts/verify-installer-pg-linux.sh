#!/usr/bin/env bash
# Verifies the shared PostgreSQL bootstrap (scripts/lib/pg-bootstrap.sh) on a stock Ubuntu container.
# Container mode never skips; see --help. CD-INSTALLER-DB-BOOTSTRAP-HARDENING.
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
IMAGE="${UKAR_VERIFY_IMAGE:-docker.io/library/ubuntu:24.04}"
CLI="${UKAR_CONTAINER_CLI:-podman}"
STAGE_DIR="/tmp/ukarv"
TMP_ROOT="${TMPDIR:-/tmp}"
TMP_ROOT="${TMP_ROOT%/}"
CONTAINER_NAME=""
STAGE_PATH=""
STUB_ROOT=""
FLOW_OUT=""
FLOW_RC=0

log()  { printf '\033[0;34m[verify]\033[0m %s\n' "$*"; }
ok()   { printf '\033[0;32m[ok]\033[0m %s\n' "$*"; }
warn() { printf '\033[0;33m[warn]\033[0m %s\n' "$*" >&2; }
die()  { printf '\033[0;31m[error]\033[0m %s\n' "$*" >&2; exit 1; }

usage() {
  cat <<'EOF'
Usage:
  scripts/verify-installer-pg-linux.sh [--image IMAGE]     container test (default; never skips)
  scripts/verify-installer-pg-linux.sh --macos-stubs       macOS server-selection logic against stub binaries
  scripts/verify-installer-pg-linux.sh --help

Container mode needs a working container runtime (default: podman; UKAR_CONTAINER_CLI=docker to
change). Without one it exits non-zero. It starts ubuntu:24.04 (UKAR_VERIFY_IMAGE / --image to change)
with the distro PostgreSQL and its DEFAULT pg_hba (never edited), cross-compiles ukar-migrate for the
container architecture and proves, in order:
  (i)   without pgvector the shared probe fails with server version, extension dir and the apt
        command, and creates no role and no database; the printed command is then executed;
  (neg) negative control: the OLD passwordless role cannot log in over 127.0.0.1 and the OLD
        UKAR_DB_URL call fails with an authentication error;
  (ii)  the shared flow passes: password login works over 127.0.0.1, a wrong password is rejected,
        ukar-migrate status prints known=true dirty=false at the latest version;
  (iii) a re-run is idempotent and pg_hba.conf is byte-identical at the end.
The container is removed by name on exit (never a prune).

--macos-stubs touches nothing real: it runs pgb_macos_ensure_server and the status parser against
stub brew/psql/pg_isready/ukar-migrate binaries with a PATH that excludes Homebrew.
EOF
}

strip() { sed -e "s/$(printf '\033')\[[0-9;]*m//g"; }

expect_match() {
  if [[ "$1" =~ $2 ]]; then ok "$3"; return 0; fi
  printf '%s\n' "--- output ---" "$1" "--- end ---"
  die "FAILED: $3 (expected /$2/)"
}

expect_no_match() {
  if [[ ! "$1" =~ $2 ]]; then ok "$3"; return 0; fi
  printf '%s\n' "--- output ---" "$1" "--- end ---"
  die "FAILED: $3 (unexpected /$2/)"
}

expect_rc() {
  [[ "$1" -eq "$2" ]] && { ok "$3"; return 0; }
  printf '%s\n' "--- output ---" "${FLOW_OUT}" "--- end ---"
  die "FAILED: $3 (exit $1, expected $2)"
}

static_checks() {
  local f bad=0
  for f in scripts/install-macos.sh scripts/install-linux.sh scripts/install.ps1 scripts/lib/pg-bootstrap.sh; do
    if grep -n -E 'UKAR_DB_URL|createuser' "${REPO_ROOT}/${f}"; then bad=1; fi
  done
  for f in scripts/install-macos.sh scripts/install-linux.sh; do
    if grep -n -E 'ukar:ukar@|PASSWORD .ukar.' "${REPO_ROOT}/${f}"; then bad=1; fi
  done
  [[ "${bad}" -eq 0 ]] || die "an installer still sets UKAR_DB_URL, creates a passwordless role or repeats the DSN"
  ok "static: no UKAR_DB_URL, no createuser, DSN and password defined only in lib/pg-bootstrap.sh"
}

as_pg() { (cd / && sudo -u postgres "$@"); }

# run_flow — the real install-linux.sh install_postgres, sourced (errexit on), output ANSI-stripped.
run_flow() {
  set +e
  FLOW_OUT="$( ( set -euo pipefail; export UKAR_INSTALLER_SOURCE_ONLY=1; source "${STAGE_DIR}/scripts/install-linux.sh"; detect_pkg_manager; install_postgres ) 2>&1 )"
  FLOW_RC=$?
  set -e
  FLOW_OUT="$(printf '%s' "${FLOW_OUT}" | strip)"
}

count_pg() { as_pg psql -X -At -c "SELECT count(*) FROM $1 WHERE $2 = 'ukar'"; }

inside() {
  export DEBIAN_FRONTEND=noninteractive
  local hba_file hba_sum host_line major fix roles dbs out rc version latest
  chmod +x "${STAGE_DIR}/bin/ukar-migrate"
  # shellcheck source=lib/pg-bootstrap.sh
  source "${STAGE_DIR}/scripts/lib/pg-bootstrap.sh"

  log "stage 0: stock Ubuntu, distro PostgreSQL, default pg_hba"
  apt-get update -qq > /tmp/apt-update.log 2>&1 || { tail -n 20 /tmp/apt-update.log; die "apt-get update failed"; }
  apt-get install -y -qq postgresql sudo ca-certificates > /tmp/apt-install.log 2>&1 || { tail -n 20 /tmp/apt-install.log; die "apt-get install postgresql failed"; }
  service postgresql start > /dev/null
  pgb_use_linux apt
  pgb_wait_ready 60
  hba_file="$(as_pg psql -X -At -c 'SHOW hba_file')"
  hba_sum="$(sha256sum "${hba_file}" | cut -d' ' -f1)"
  host_line="$(grep -E '^host[[:space:]]+all[[:space:]]+all[[:space:]]+127\.0\.0\.1/32' "${hba_file}")" || die "default pg_hba has no 127.0.0.1/32 rule"
  log "default pg_hba (untouched): ${host_line}"
  expect_no_match "${host_line}" '[[:space:]]trust[[:space:]]*$' "pg_hba requires authentication for 127.0.0.1 (not trust)"
  pgb_q postgres "SHOW server_version_num"
  major=$((PGB_OUT / 10000))
  pgb_q postgres "SHOW server_version"
  log "server ${PGB_OUT}, major ${major}"

  log "stage (i): shared flow WITHOUT pgvector must stop and create nothing"
  run_flow
  expect_rc "${FLOW_RC}" 1 "(i) the flow exits non-zero"
  expect_match "${FLOW_OUT}" "server version : ${major}\." "(i) output names the server version"
  expect_match "${FLOW_OUT}" "extension dir  : /usr/share/postgresql/${major}/extension" "(i) output names the extension dir"
  expect_match "${FLOW_OUT}" "fix            : sudo apt install postgresql-${major}-pgvector" "(i) output names the apt command"
  roles="$(count_pg pg_roles rolname)"
  dbs="$(count_pg pg_database datname)"
  [[ "${roles}" == "0" && "${dbs}" == "0" ]] || die "FAILED: (i) role/database exist after a failed probe (roles=${roles} dbs=${dbs})"
  ok "(i) no role ukar and no database ukar were created"
  fix="$(printf '%s\n' "${FLOW_OUT}" | sed -n 's/^  fix  *: //p' | sed -n '1p')"
  log "running the command the probe printed: ${fix} (with -y)"
  bash -c "${fix/apt install/apt install -y}" > /tmp/apt-pgvector.log 2>&1 || { tail -n 20 /tmp/apt-pgvector.log; die "the printed fix command failed"; }
  [[ -f "/usr/share/postgresql/${major}/extension/vector.control" ]] || die "vector.control missing after the printed fix command"
  ok "(i) the printed fix command installs pgvector"

  log "stage (neg): negative control, the OLD passwordless role under the default pg_hba"
  as_pg psql -X -v ON_ERROR_STOP=1 -c "CREATE ROLE ukar WITH SUPERUSER LOGIN;" > /dev/null
  as_pg createdb --owner=ukar ukar
  rc=0
  out="$(PGPASSWORD='' psql -X -w -h 127.0.0.1 -U ukar -d ukar -Atc 'select 1' 2>&1)" || rc=$?
  log "old role, TCP login without a password: exit ${rc}: ${out}"
  [[ "${rc}" -ne 0 ]] || die "NEGATIVE CONTROL FAILED: the passwordless role logged in over TCP (hypothesis refuted)"
  expect_match "${out}" "no password supplied|password authentication failed" "(neg) HYPOTHESIS REAL: passwordless role is rejected over 127.0.0.1"
  rc=0
  out="$(UKAR_DB_URL='postgres://ukar@localhost/ukar' "${STAGE_DIR}/bin/ukar-migrate" up 2>&1)" || rc=$?
  log "old call UKAR_DB_URL=... ukar-migrate up: exit ${rc}: ${out}"
  [[ "${rc}" -ne 0 ]] || die "NEGATIVE CONTROL FAILED: the old migrate call succeeded"
  expect_match "${out}" "password authentication failed|no password supplied" "(neg) the old call fails with an authentication error (ukar-migrate ignores UKAR_DB_URL and uses the default ukar:ukar DSN)"
  as_pg psql -X -v ON_ERROR_STOP=1 -c "DROP DATABASE ukar" > /dev/null
  as_pg psql -X -v ON_ERROR_STOP=1 -c "DROP ROLE ukar" > /dev/null

  log "stage (ii): shared flow with pgvector present"
  run_flow
  expect_rc "${FLOW_RC}" 0 "(ii) the flow succeeds"
  expect_match "${FLOW_OUT}" "Creating role ukar" "(ii) the role was created by the flow"
  expect_match "${FLOW_OUT}" "Migrations verified \(version=([0-9]+) dirty=false latest=([0-9]+) known=true\)" "(ii) status reports dirty=false known=true"
  version="${BASH_REMATCH[1]}"
  latest="${BASH_REMATCH[2]}"
  [[ "${version}" == "${latest}" ]] || die "FAILED: (ii) version ${version} != latest ${latest}"
  ok "(ii) ukar-migrate up reached the latest version (${version})"
  out="$(PGPASSWORD=ukar psql -X -w -h 127.0.0.1 -U ukar -d ukar -Atc 'select current_user')"
  [[ "${out}" == "ukar" ]] || die "FAILED: password login returned '${out}'"
  ok "(ii) password login for the role over 127.0.0.1 works"
  rc=0
  out="$(PGPASSWORD=wrong psql -X -w -h 127.0.0.1 -U ukar -d ukar -Atc 'select 1' 2>&1)" || rc=$?
  [[ "${rc}" -ne 0 ]] || die "FAILED: a wrong password was accepted (server is on trust auth)"
  expect_match "${out}" "password authentication failed" "(ii) a wrong password is rejected (password auth is enforced)"
  out="$(UKAR_PG_DSN="${PGB_DSN}" "${STAGE_DIR}/bin/ukar-migrate" status)"
  expect_match "${out}" "^version=${latest} dirty=false latest=${latest} known=true$" "(ii) ukar-migrate status: ${out}"

  log "stage (iii): re-run is idempotent"
  run_flow
  expect_rc "${FLOW_RC}" 0 "(iii) the re-run succeeds"
  expect_match "${FLOW_OUT}" "Role ukar exists: resetting its password" "(iii) the re-run takes the ALTER ROLE path"
  expect_match "${FLOW_OUT}" "Migrations verified \(version=${latest} dirty=false latest=${latest} known=true\)" "(iii) status is unchanged"
  roles="$(count_pg pg_roles rolname)"
  [[ "${roles}" == "1" ]] || die "FAILED: (iii) expected exactly one role ukar, found ${roles}"
  [[ "$(sha256sum "${hba_file}" | cut -d' ' -f1)" == "${hba_sum}" ]] || die "FAILED: pg_hba.conf changed"
  ok "(iii) one role, pg_hba.conf byte-identical to the stock file"
  ok "ALL CONTAINER STAGES PASSED"
}

cleanup_container() {
  if [[ -n "${CONTAINER_NAME}" ]]; then "${CLI}" rm -f "${CONTAINER_NAME}" > /dev/null 2>&1 || warn "could not remove container ${CONTAINER_NAME}"; fi
  if [[ -n "${STAGE_PATH}" && "${STAGE_PATH}" == */ukar-verify-pg.* ]]; then rm -rf "${STAGE_PATH}"; fi
}

run_container() {
  local arch goarch rc=0
  command -v "${CLI}" > /dev/null 2>&1 || die "container runtime '${CLI}' not found (UKAR_CONTAINER_CLI=docker to change); this test never skips"
  "${CLI}" info > /dev/null 2>&1 || die "'${CLI} info' failed: the container runtime is not reachable (podman machine start?); this test never skips"
  command -v go > /dev/null 2>&1 || die "go not found in PATH"
  static_checks
  log "pulling ${IMAGE}"
  "${CLI}" pull -q "${IMAGE}" > /dev/null || die "could not pull ${IMAGE}"
  arch="$("${CLI}" run --rm "${IMAGE}" uname -m | tr -d '[:space:]')" || die "could not run ${IMAGE}"
  case "${arch}" in
    aarch64|arm64) goarch=arm64 ;;
    x86_64|amd64)  goarch=amd64 ;;
    *) die "unsupported container architecture '${arch}'" ;;
  esac
  STAGE_PATH="$(mktemp -d "${TMP_ROOT}/ukar-verify-pg.XXXXXX")"
  CONTAINER_NAME="ukar-verify-pg-$$-$(date +%s)"
  trap cleanup_container EXIT
  mkdir -p "${STAGE_PATH}/scripts/lib" "${STAGE_PATH}/bin"
  cp "${REPO_ROOT}/scripts/lib/pg-bootstrap.sh" "${STAGE_PATH}/scripts/lib/"
  cp "${REPO_ROOT}/scripts/install-linux.sh" "${STAGE_PATH}/scripts/"
  cp "${REPO_ROOT}/scripts/verify-installer-pg-linux.sh" "${STAGE_PATH}/"
  log "cross-compiling ukar-migrate for linux/${goarch}"
  (cd "${REPO_ROOT}" && GOOS=linux GOARCH="${goarch}" CGO_ENABLED=0 go build -mod=mod -trimpath -o "${STAGE_PATH}/bin/ukar-migrate" ./cmd/ukar-migrate/) || die "ukar-migrate cross-compile failed"
  "${CLI}" create --name "${CONTAINER_NAME}" "${IMAGE}" bash "${STAGE_DIR}/verify-installer-pg-linux.sh" --inside > /dev/null || die "could not create the container"
  "${CLI}" cp "${STAGE_PATH}/." "${CONTAINER_NAME}:${STAGE_DIR}" || die "could not copy the test files into the container"
  "${CLI}" start -a "${CONTAINER_NAME}" || rc=$?
  [[ "${rc}" -eq 0 ]] || die "CONTAINER TEST FAILED (exit ${rc})"
  ok "CONTAINER TEST PASSED on ${IMAGE} (linux/${goarch})"
}

write_stubs() {
  mkdir -p "${STUB_ROOT}/bin-brew" "${STUB_ROOT}/bin-pg" "${STUB_ROOT}/opt"
  cat > "${STUB_ROOT}/bin-pg/psql" <<'EOF'
#!/usr/bin/env bash
echo "psql $*" >> "${STUB_LOG}"
sql=""
while [[ $# -gt 0 ]]; do case "$1" in -c) sql="$2"; shift 2 ;; *) shift ;; esac; done
if [[ -n "${STUB_PSQL_FAIL:-}" && "${sql}" == *"${STUB_PSQL_FAIL}"* ]]; then echo "ERROR: simulated failure" >&2; exit 1; fi
case "${sql}" in
  *pg_available_extensions*) [[ "${STUB_VECTOR:-1}" == "1" ]] && echo 1 ;;
  "SHOW server_version") echo "${STUB_VERSION:-16.4}" ;;
  "SHOW server_version_num") echo "${STUB_VERSION_NUM:-160004}" ;;
  *pg_config*) echo "/stub/share" ;;
  *"FROM pg_roles"*) [[ "${STUB_ROLE_EXISTS:-0}" == "1" ]] && echo 1 ;;
  *"FROM pg_database"*) [[ "${STUB_DB_EXISTS:-0}" == "1" ]] && echo 1 ;;
  *"SELECT extversion"*) echo 0.8.0 ;;
esac
exit 0
EOF
  printf '#!/usr/bin/env bash\nexit "${STUB_ISREADY_RC:-0}"\n' > "${STUB_ROOT}/bin-pg/pg_isready"
  cat > "${STUB_ROOT}/bin-pg/ukar-migrate" <<'EOF'
#!/usr/bin/env bash
echo "ukar-migrate $1 UKAR_PG_DSN=${UKAR_PG_DSN:-unset} UKAR_DB_URL=${UKAR_DB_URL:-unset}" >> "${STUB_LOG}"
if [[ "$1" == "status" ]]; then echo "${STUB_STATUS}"; exit "${STUB_STATUS_RC:-0}"; fi
exit 0
EOF
  cat > "${STUB_ROOT}/bin-brew/brew" <<'EOF'
#!/usr/bin/env bash
echo "brew $*" >> "${STUB_LOG}"
case "$1" in
  --prefix) echo "${STUB_ROOT}/opt/$2" ;;
  list) grep -qx "$2" "${STUB_ROOT}/installed"; exit $? ;;
  install)
    shift
    for f in "$@"; do
      echo "$f" >> "${STUB_ROOT}/installed"
      case "$f" in postgresql@*) mkdir -p "${STUB_ROOT}/opt/$f/bin"; cp "${STUB_ROOT}/bin-pg/psql" "${STUB_ROOT}/bin-pg/pg_isready" "${STUB_ROOT}/opt/$f/bin/" ;; esac
    done ;;
esac
exit 0
EOF
  chmod +x "${STUB_ROOT}"/bin-pg/* "${STUB_ROOT}"/bin-brew/*
}

reset_stubs() {
  rm -rf "${STUB_ROOT}/opt" "${STUB_ROOT}/installed"
  mkdir -p "${STUB_ROOT}/opt"
  : > "${STUB_ROOT}/installed"
  : > "${STUB_LOG}"
  unset STUB_VECTOR STUB_VERSION STUB_ROLE_EXISTS STUB_DB_EXISTS STUB_STATUS STUB_STATUS_RC STUB_PSQL_FAIL
  export STUB_PORT_OPEN=0
}

with_formula() {
  mkdir -p "${STUB_ROOT}/opt/$1/bin"
  cp "${STUB_ROOT}/bin-pg/psql" "${STUB_ROOT}/bin-pg/pg_isready" "${STUB_ROOT}/opt/$1/bin/"
  echo "$1" >> "${STUB_ROOT}/installed"
}

# stub_case BODY — run BODY in a subshell with errexit on; sets FLOW_OUT (ANSI-stripped) and FLOW_RC.
stub_case() {
  set +e
  FLOW_OUT="$( ( set -euo pipefail; eval "$1" ) 2>&1 )"
  FLOW_RC=$?
  set -e
  FLOW_OUT="$(printf '%s' "${FLOW_OUT}" | strip)"
}

stub_log() { cat "${STUB_LOG}"; }

macos_stubs() {
  STUB_ROOT="$(mktemp -d "${TMP_ROOT}/ukar-verify-pg-stubs.XXXXXX")"
  trap 'rm -rf "${STUB_ROOT}"' EXIT
  export STUB_ROOT STUB_LOG="${STUB_ROOT}/calls.log"
  write_stubs
  export PATH="${STUB_ROOT}/bin-brew:${STUB_ROOT}/bin-pg:/usr/bin:/bin"
  [[ "$(command -v psql)" == "${STUB_ROOT}/bin-pg/psql" && "$(command -v brew)" == "${STUB_ROOT}/bin-brew/brew" ]] || die "refusing to run: psql/brew do not resolve to the stubs"
  # shellcheck source=lib/pg-bootstrap.sh
  source "${REPO_ROOT}/scripts/lib/pg-bootstrap.sh"
  pgb_port_open() { [[ "${STUB_PORT_OPEN}" == "1" ]]; }

  log "M1: nothing on :5432, nothing installed -> provision postgresql@17 + pgvector"
  reset_stubs
  stub_case 'pgb_macos_ensure_server; echo "BIN_DIR=${PGB_BIN_DIR}"'
  expect_rc "${FLOW_RC}" 0 "M1 exits 0"
  expect_match "$(stub_log)" "brew install postgresql@17" "M1 installs postgresql@17"
  expect_match "$(stub_log)" "brew install pgvector" "M1 installs pgvector"
  expect_match "$(stub_log)" "brew services start postgresql@17" "M1 starts postgresql@17"
  expect_match "${FLOW_OUT}" "BIN_DIR=${STUB_ROOT}/opt/postgresql@17/bin" "M1 uses the postgresql@17 bin dir (no PATH pin)"
  expect_no_match "$(stub_log)" "CREATE|ALTER" "M1 creates nothing"

  log "M1b: already installed, server stopped -> no reinstall, only start"
  reset_stubs
  with_formula postgresql@17
  echo pgvector >> "${STUB_ROOT}/installed"
  stub_case 'pgb_macos_ensure_server'
  expect_rc "${FLOW_RC}" 0 "M1b exits 0"
  expect_no_match "$(stub_log)" "brew install" "M1b does not reinstall"
  expect_match "$(stub_log)" "brew services start postgresql@17" "M1b starts the service"

  log "M2: a running postgresql@16 already passes the probe -> reuse it"
  reset_stubs
  with_formula postgresql@16
  export STUB_PORT_OPEN=1
  stub_case 'pgb_macos_ensure_server; echo "BIN_DIR=${PGB_BIN_DIR}"'
  expect_rc "${FLOW_RC}" 0 "M2 exits 0"
  expect_match "${FLOW_OUT}" "Reusing the PostgreSQL 16.4 already serving port 5432" "M2 reuses the working server"
  expect_match "${FLOW_OUT}" "BIN_DIR=${STUB_ROOT}/opt/postgresql@16/bin" "M2 uses that server's client tools"
  expect_no_match "$(stub_log)" "brew install|brew services" "M2 installs and starts nothing"

  log "M3: a running postgresql@16 without pgvector -> stop, name it, create nothing"
  reset_stubs
  with_formula postgresql@16
  export STUB_PORT_OPEN=1 STUB_VECTOR=0
  stub_case 'pgb_macos_ensure_server'
  expect_rc "${FLOW_RC}" 1 "M3 exits non-zero"
  expect_match "${FLOW_OUT}" "server version : 16.4" "M3 names the server version"
  expect_match "${FLOW_OUT}" "extension dir  : /stub/share/extension" "M3 names the extension dir"
  expect_match "${FLOW_OUT}" "fix            : brew install postgresql@17 pgvector" "M3 names the brew fix"
  expect_match "${FLOW_OUT}" "brew services start postgresql@17" "M3 names the service start"
  expect_match "${FLOW_OUT}" "brew services stop postgresql@16" "M3 names the option for the old server"
  expect_no_match "$(stub_log)" "brew install|CREATE|ALTER" "M3 installs and creates nothing"

  log "M4: port busy but no client tools anywhere -> clear stop"
  reset_stubs
  export STUB_PORT_OPEN=1
  stub_case 'PATH="${STUB_ROOT}/bin-brew:/usr/bin:/bin"; pgb_macos_ensure_server'
  expect_rc "${FLOW_RC}" 1 "M4 exits non-zero"
  expect_match "${FLOW_OUT}" "no psql was found to inspect it" "M4 says what is missing"

  log "M5: full flow on a reused server: probe first, role, database, extension, migrate with UKAR_PG_DSN"
  reset_stubs
  with_formula postgresql@16
  export STUB_PORT_OPEN=1 STUB_STATUS="version=12 dirty=false latest=12 known=true"
  stub_case 'pgb_macos_ensure_server; pgb_bootstrap "${STUB_ROOT}/bin-pg/ukar-migrate"'
  expect_rc "${FLOW_RC}" 0 "M5 exits 0"
  expect_match "$(stub_log | tr '\n' '|')" "pg_available_extensions.*CREATE ROLE ukar WITH SUPERUSER LOGIN PASSWORD 'ukar'.*CREATE DATABASE ukar OWNER ukar.*CREATE EXTENSION IF NOT EXISTS vector.*ukar-migrate up UKAR_PG_DSN=postgres://ukar:ukar@localhost:5432/ukar\?sslmode=disable UKAR_DB_URL=unset.*ukar-migrate status" "M5 order: probe, role, database, extension, migrate up, status; UKAR_DB_URL never set"
  reset_stubs
  with_formula postgresql@16
  export STUB_PORT_OPEN=1 STUB_ROLE_EXISTS=1 STUB_DB_EXISTS=1 STUB_STATUS="version=12 dirty=false latest=12 known=true"
  stub_case 'pgb_macos_ensure_server; pgb_bootstrap "${STUB_ROOT}/bin-pg/ukar-migrate"'
  expect_rc "${FLOW_RC}" 0 "M5b re-run exits 0"
  expect_match "$(stub_log)" "ALTER ROLE ukar WITH PASSWORD 'ukar'" "M5b resets the password of the existing role"
  expect_no_match "$(stub_log)" "CREATE ROLE|CREATE DATABASE" "M5b creates neither role nor database again"

  log "M6: the real install-macos.sh install_postgres, sourced, wired to the stubs"
  reset_stubs
  with_formula postgresql@16
  mkdir -p "${STUB_ROOT}/bin"
  cp "${STUB_ROOT}/bin-pg/ukar-migrate" "${STUB_ROOT}/bin/ukar-migrate"
  export STUB_PORT_OPEN=1 STUB_STATUS="version=12 dirty=false latest=12 known=true"
  stub_case 'export UKAR_INSTALLER_SOURCE_ONLY=1; source "${REPO_ROOT}/scripts/install-macos.sh"; pgb_port_open() { [[ "${STUB_PORT_OPEN}" == "1" ]]; }; UKAR_DIR="${STUB_ROOT}"; install_postgres'
  expect_rc "${FLOW_RC}" 0 "M6 install_postgres exits 0"
  expect_match "$(stub_log | tr '\n' '|')" "pg_available_extensions.*CREATE ROLE ukar.*ukar-migrate up UKAR_PG_DSN=postgres://ukar:ukar@localhost:5432/ukar\?sslmode=disable UKAR_DB_URL=unset.*ukar-migrate status" "M6 install_postgres runs the shared flow (no UKAR_DB_URL, no PATH pin)"

  log "M7: missing ukar-migrate -> loud warning, password masked in the printed DSN"
  reset_stubs
  with_formula postgresql@16
  export STUB_PORT_OPEN=1
  stub_case 'pgb_macos_ensure_server; pgb_bootstrap "${STUB_ROOT}/no-such-ukar-migrate"'
  expect_rc "${FLOW_RC}" 0 "M7 exits 0 (the skip is explicit)"
  expect_match "${FLOW_OUT}" "migrations were NOT applied" "M7 warns that migrations were skipped"
  expect_match "${FLOW_OUT}" "UKAR_PG_DSN='postgres://ukar:\[MASKED\]@" "M7 prints the DSN with the password masked"
  expect_no_match "${FLOW_OUT}" "ukar:ukar@" "M7 never prints the password"

  log "M8: a failing CREATE ROLE is fatal and its printed statement is masked"
  reset_stubs
  with_formula postgresql@16
  export STUB_PORT_OPEN=1 STUB_PSQL_FAIL="CREATE ROLE"
  stub_case 'pgb_macos_ensure_server; pgb_bootstrap "${STUB_ROOT}/bin-pg/ukar-migrate"'
  expect_rc "${FLOW_RC}" 1 "M8 exits non-zero"
  expect_match "${FLOW_OUT}" "PASSWORD '\[MASKED\]'" "M8 masks the password in the printed statement"
  expect_no_match "${FLOW_OUT}" "PASSWORD 'ukar'" "M8 never prints the password"

  log "status parser: fail on dirty, unknown, behind, none, unreadable, command failure"
  check_status() {   # STATUS_LINE EXPECTED_EXIT STATUS_EXIT MESSAGE_REGEX
    reset_stubs
    export STUB_STATUS="$1" STUB_STATUS_RC="$3"
    stub_case 'pgb_verify_status "${STUB_ROOT}/bin-pg/ukar-migrate"'
    expect_rc "${FLOW_RC}" "$2" "status '$1' (command exit $3) -> exit $2"
    expect_match "${FLOW_OUT}" "$4" "  ...for the right reason (/$4/)"
  }
  check_status "version=12 dirty=false latest=12 known=true" 0 0 "Migrations verified"
  check_status "version=12 dirty=true latest=12 known=true" 1 0 "the database is dirty"
  check_status "version=12 dirty=false latest=12 known=false" 1 0 "unknown to this ukar-migrate"
  check_status "version=11 dirty=false latest=12 known=true" 1 0 "not at the latest migration"
  check_status "version=none dirty=false latest=12 known=true" 1 0 "no migration is applied"
  check_status "something unexpected" 1 0 "output is unreadable"
  check_status "version=12 dirty=false latest=12 known=true" 1 3 "ukar-migrate status failed"
  ok "ALL MACOS STUB CHECKS PASSED (logic only: no real brew, no real PostgreSQL)"
}

main() {
  local mode="container"
  while [[ $# -gt 0 ]]; do
    case "$1" in
      --inside) mode="inside"; shift ;;
      --macos-stubs) mode="stubs"; shift ;;
      --image) [[ $# -ge 2 ]] || die "--image needs a value"; IMAGE="$2"; shift 2 ;;
      -h|--help) usage; exit 0 ;;
      *) usage >&2; die "unknown argument: $1" ;;
    esac
  done
  case "${mode}" in
    inside) inside ;;
    stubs) macos_stubs ;;
    *) run_container ;;
  esac
}

main "$@"