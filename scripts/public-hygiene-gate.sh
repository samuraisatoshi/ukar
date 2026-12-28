#!/usr/bin/env bash
# public-hygiene-gate.sh — Fail-closed pre-publish hygiene check for Ukar.
# Usage:
#   bash scripts/public-hygiene-gate.sh [--root <dir>] [--audit-only | --strict] [--public-export]

set -euo pipefail

ROOT="."
MODE="strict"
PUBLIC_EXPORT="0"

while [[ $# -gt 0 ]]; do
  case "$1" in
    --root)
      ROOT="$2"
      shift 2
      ;;
    --audit-only)
      MODE="audit"
      shift
      ;;
    --strict)
      MODE="strict"
      shift
      ;;
    --public-export)
      PUBLIC_EXPORT="1"
      shift
      ;;
    -h|--help)
      sed -n '2,5p' "$0"
      exit 0
      ;;
    *)
      echo "Unknown option: $1" >&2
      exit 2
      ;;
  esac
done

if [[ ! -d "$ROOT" ]]; then
  echo "Error: root directory not found: $ROOT" >&2
  exit 2
fi

python3 - "$ROOT" "$MODE" "$PUBLIC_EXPORT" <<'PY'
import os
import re
import sys

root = os.path.abspath(sys.argv[1])
mode = sys.argv[2]
public_export = sys.argv[3] == "1"

B = "a" + "sb"
BU = B.upper()
FORBIDDEN_PATHS = [
    "obsidian-vault",
    "releases",
    f"cmd/{B}-core",
    f"cmd/{B}-migrate-jarvis",
    f"{B}-mcp",
    f"{B}-web",
    f".{B}",
    f"{BU}.md",
    ".mcp.json",
    "opencode-compatibility-plan.txt",
    "viewer/obsidian-vault",
    "viewer/.mcp.json",
    "viewer/config/jarvis.yaml",
    "config/jarvis.yaml",
    "vault-index",
    "scripts/vault-bakeoff",
]

SKIP_DIRS = {
    ".git",
    "node_modules",
    "dist",
    "mcp",
    ".lake",
    "obsidian-vault",
    "releases",
}

# In --public-export mode, only this gate script is skipped; local-only migration
# files must be absent.
SKIP_FILES = {"scripts/public-hygiene-gate.sh"} if public_export else {
    "scripts/public-hygiene-gate.sh",
    f"scripts/migrate-from-{B}.js",
    "docs/rebrand-ukar-plan.md",
}

BINARY_EXTS = {
    ".png", ".jpg", ".jpeg", ".gif", ".ico", ".svg", ".webp", ".woff", ".woff2",
    ".ttf", ".eot", ".pdf", ".zip", ".gz", ".tar", ".tgz", ".exe", ".dll", ".so",
    ".dylib", ".bin", ".db", ".sqlite", ".sqlite3", ".pyc", ".o", ".a",
}

LEGACY_BRAND_TOKEN = "a" + "sb"
LEGACY_CORP_TOKEN = "m" + "c1"
LEGACY_CORP_RE_STR = r"m" + r"c[-_ ]?1"
LEGACY_FULL_NAME_RE_STR = r"Agentic[\s_-]*" + r"Software[\s_-]*" + r"Builder"

BRAND_PATTERNS = {
    "legacy_env_var": re.compile(r"\b" + LEGACY_BRAND_TOKEN.upper() + r"_[A-Z0-9_]+\b"),
    "legacy_http_header": re.compile(r"X-" + LEGACY_BRAND_TOKEN.upper() + r"-"),
    "legacy_uri_scheme": re.compile(LEGACY_BRAND_TOKEN + r"://"),
    "legacy_brand_any": re.compile(LEGACY_BRAND_TOKEN, re.I),
    "legacy_full_name": re.compile(LEGACY_FULL_NAME_RE_STR, re.I),
    "legacy_jarvis": re.compile(r"j" + r"arvis", re.I),
}

ALLOWED_LOCAL_USERS = {
    "alice", "bob", "dev", "me", "runner", "runneradmin", "someone", "u", "user", "x", "you",
}
LOCAL_USER_PATH_RE = re.compile(r"(?:/Users/|/home/|C:\\\\?Users\\\\?)([A-Za-z0-9._-]+)", re.I)

ALLOWED_TS_NET_HOSTS = {
    "example.ts.net",
    "host.ts.net",
    "machine.tailnet.ts.net",
    "my-mac.tailnet.ts.net",
    "demo.tailnet.ts.net",
    "evil.ts.net",
    "example.tailnet.ts.net",
}
TS_NET_HOST_RE = re.compile(r"\b([A-Za-z0-9-]+(?:\.[A-Za-z0-9-]+)*\.ts\.net)\b", re.I)
TS_CGNAT_RE = re.compile(r"\b(100\.(?:6[4-9]|[7-9]\d|1[01]\d|12[0-7])\.\d{1,3}\.\d{1,3})\b")

LEAK_PATTERNS = {
    "corp_domain": re.compile(LEGACY_CORP_RE_STR, re.I),
    "gcp_billing_id": re.compile(r"\bbilling-[0-9]{5,}\b", re.I),
    "internal_tenant_sa": re.compile(r"\bmo-(?:bi|svc)-[a-z0-9-]+\b", re.I),
    "legacy_product": re.compile(r"m" + r"enu.{0,15}o" + r"cr", re.I),
    "legacy_contracts": re.compile(r"curation-queue|market-intelligence-period|registros\.md|WTM-AR-SDK", re.I),
}

HASH_ONLY_FILES = {"go.sum"}

SECRET_PATTERNS = {
    "aws_access_key": re.compile(r"AKIA[0-9A-Z]{16}"),
    "github_token": re.compile(r"gh[pousr]_[A-Za-z0-9]{20,}"),
    "api_sk_token": re.compile(r"\bsk-[A-Za-z0-9]{20,}"),
    "slack_token": re.compile(r"xox[baprs]-[A-Za-z0-9-]{10,}"),
    "private_key_block": re.compile(r"-----BEGIN (?:RSA |EC |OPENSSH )?PRIVATE KEY-----"),
}

PLACEHOLDER_SUBSTRINGS = (
    "example",
    "placeholder",
    "redacted",
    "dummy",
    "fake",
    "your-",
    "<your",
    "xxxx",
    "00000000",
    "test-token",
    "test_token",
    "hygiene:synthetic-test-fixture",
)

violations = {
    "forbidden_paths": [],
    "brand_leftovers": {},
    "private_leaks": {},
    "secret_hits": {},
    "license_issues": [],
}
samples = {
    "brand_leftovers": {},
    "private_leaks": {},
    "secret_hits": {},
}

# 1. Check forbidden private/legacy paths.
for rel in FORBIDDEN_PATHS:
    full = os.path.join(root, rel)
    if os.path.exists(full):
        violations["forbidden_paths"].append(rel)

# 2-4. Scan text files.
scanned_files = 0
for dirpath, dirnames, filenames in os.walk(root):
    dirnames[:] = sorted(d for d in dirnames if d not in SKIP_DIRS)
    for fname in sorted(filenames):
        full = os.path.join(dirpath, fname)
        rel = os.path.relpath(full, root).replace(os.sep, "/")
        if rel in SKIP_FILES or rel == "cmd/a" + "sb-core/a" + "sb-core":
            continue
        if rel in HASH_ONLY_FILES or rel.endswith("package-lock.json"):
            continue
        if os.path.islink(full):
            target = os.readlink(full)
            if target.startswith("/") or re.search(LEGACY_BRAND_TOKEN + "|" + LEGACY_CORP_RE_STR, target, re.I):
                violations["forbidden_paths"].append(f"symlink:{rel}->{target}")
            if not os.path.exists(full):
                violations["forbidden_paths"].append(f"broken_symlink:{rel}->{target}")
            continue
        if re.search(LEGACY_BRAND_TOKEN + "|" + LEGACY_CORP_RE_STR + r"|jarvis", rel, re.I):
            violations["forbidden_paths"].append(f"filename:{rel}")
        _, ext = os.path.splitext(fname.lower())
        if ext in BINARY_EXTS:
            continue
        try:
            with open(full, "rb") as fh:
                raw = fh.read()
        except OSError:
            continue
        if b"\x00" in raw[:4096]:
            continue
        text = raw.decode("utf-8", errors="ignore")
        scanned_files += 1

        for name, rx in BRAND_PATTERNS.items():
            scan_text = text
            if name == "legacy_brand_any" and rel == "go.mod":
                scan_text = scan_text.replace("luc" + LEGACY_BRAND_TOKEN + "-eyer", "")
            hits = rx.findall(scan_text)
            if hits:
                violations["brand_leftovers"][name] = violations["brand_leftovers"].get(name, 0) + len(hits)
                samples["brand_leftovers"].setdefault(name, [])
                if len(samples["brand_leftovers"][name]) < 3:
                    samples["brand_leftovers"][name].append(f"{rel} ({len(hits)})")

        for name, rx in LEAK_PATTERNS.items():
            hits = rx.findall(text)
            if hits:
                violations["private_leaks"][name] = violations["private_leaks"].get(name, 0) + len(hits)
                samples["private_leaks"].setdefault(name, [])
                if len(samples["private_leaks"][name]) < 3:
                    samples["private_leaks"][name].append(f"{rel} ({len(hits)})")

        bad_users = [
            u for u in LOCAL_USER_PATH_RE.findall(text)
            if u.lower() not in ALLOWED_LOCAL_USERS and u != "..." and not u.startswith("<")
        ]
        if bad_users:
            violations["private_leaks"]["local_user_path"] = violations["private_leaks"].get("local_user_path", 0) + len(bad_users)
            samples["private_leaks"].setdefault("local_user_path", [])
            if len(samples["private_leaks"]["local_user_path"]) < 3:
                samples["private_leaks"]["local_user_path"].append(f"{rel} ({bad_users[0]})")

        bad_ts_hosts = [
            h for h in TS_NET_HOST_RE.findall(text)
            if h.lower() not in ALLOWED_TS_NET_HOSTS
        ]
        if bad_ts_hosts:
            violations["private_leaks"]["non_placeholder_ts_net"] = violations["private_leaks"].get("non_placeholder_ts_net", 0) + len(bad_ts_hosts)
            samples["private_leaks"].setdefault("non_placeholder_ts_net", [])
            if len(samples["private_leaks"]["non_placeholder_ts_net"]) < 3:
                samples["private_leaks"]["non_placeholder_ts_net"].append(f"{rel} ({bad_ts_hosts[0]})")

        bad_cgnat = [
            ip for ip in TS_CGNAT_RE.findall(text)
            if not ip.startswith("100.64.0.")
        ]
        if bad_cgnat:
            violations["private_leaks"]["non_doc_tailscale_cgnat"] = violations["private_leaks"].get("non_doc_tailscale_cgnat", 0) + len(bad_cgnat)
            samples["private_leaks"].setdefault("non_doc_tailscale_cgnat", [])
            if len(samples["private_leaks"]["non_doc_tailscale_cgnat"]) < 3:
                samples["private_leaks"]["non_doc_tailscale_cgnat"].append(f"{rel} ({bad_cgnat[0]})")

        for idx, line in enumerate(text.splitlines(), 1):
            low = line.lower()
            if any(p in low for p in PLACEHOLDER_SUBSTRINGS):
                continue
            for name, rx in SECRET_PATTERNS.items():
                if rx.search(line):
                    violations["secret_hits"][name] = violations["secret_hits"].get(name, 0) + 1
                    samples["secret_hits"].setdefault(name, [])
                    if len(samples["secret_hits"][name]) < 3:
                        samples["secret_hits"][name].append(f"{rel}:{idx}")

# 5. License, Notice, and Commercial License checks (AGPL-3.0-only + Dual Licensing).
REQUIRED_FILE_TOKENS = {
    "LICENSE": [
        "GNU AFFERO GENERAL PUBLIC LICENSE",
        "Version 3, 19 November 2007",
    ],
    "NOTICE": [
        "Júlio Fábio de O. Chagas",
        "AGPL-3.0-only",
    ],
    "COMMERCIAL-LICENSE.md": [
        "Júlio Fábio de O. Chagas",
        "AGPL-3.0-only",
    ],
}
for req_file, req_tokens in REQUIRED_FILE_TOKENS.items():
    path = os.path.join(root, req_file)
    if not os.path.isfile(path):
        violations["license_issues"].append(f"missing root {req_file}")
        continue
    content = open(path, encoding="utf-8", errors="ignore").read()
    for tok in req_tokens:
        if tok not in content:
            violations["license_issues"].append(f"{req_file} missing token: {tok}")
    if req_file == "LICENSE" and re.search(r"SPDX-License-Identifier:\s*MIT\s*$", content, re.M):
        violations["license_issues"].append("LICENSE must not claim plain SPDX-License-Identifier: MIT")
    if "[CONTACT_EMAIL]" in content:
        violations["license_issues"].append(f"{req_file} still contains [CONTACT_EMAIL] placeholder")

total_issues = (
    len(violations["forbidden_paths"])
    + sum(violations["brand_leftovers"].values())
    + sum(violations["private_leaks"].values())
    + sum(violations["secret_hits"].values())
    + len(violations["license_issues"])
)

print(f"[public-hygiene-gate] root={root} mode={mode} scanned_files={scanned_files}")
print(f"  forbidden_paths ({len(violations['forbidden_paths'])}): {violations['forbidden_paths']}")
print(f"  brand_leftovers ({sum(violations['brand_leftovers'].values())}):")
for k, v in sorted(violations["brand_leftovers"].items()):
    print(f"    - {k}: {v} hits (samples: {', '.join(samples['brand_leftovers'][k])})")
print(f"  private_leaks ({sum(violations['private_leaks'].values())}):")
for k, v in sorted(violations["private_leaks"].items()):
    print(f"    - {k}: {v} hits (samples: {', '.join(samples['private_leaks'][k])})")
print(f"  secret_hits ({sum(violations['secret_hits'].values())}):")
for k, v in sorted(violations["secret_hits"].items()):
    print(f"    - {k}: {v} hits (samples: {', '.join(samples['secret_hits'][k])})")
print(f"  license_issues ({len(violations['license_issues'])}): {violations['license_issues']}")

if total_issues == 0:
    print("[public-hygiene-gate] OK: clean for public Ukar release")
    sys.exit(0)

if mode == "audit":
    print(f"[public-hygiene-gate] AUDIT COMPLETE: {total_issues} total finding(s) (exit 0 in --audit-only)")
    sys.exit(0)

print(f"[public-hygiene-gate] FAIL: {total_issues} finding(s) block public release")
sys.exit(1)
PY
