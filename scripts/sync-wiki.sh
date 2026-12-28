#!/usr/bin/env bash
# Publish top-level docs/*.md pages to the GitHub Wiki repository.
#
# Usage:
#   bash scripts/sync-wiki.sh --dry-run
#   bash scripts/sync-wiki.sh
#
# Environment overrides:
#   WIKI_URL  Git remote for the Wiki repo (default: https://github.com/samuraisatoshi/ukar.wiki.git)
#   REPO_URL  GitHub repository URL (default: https://github.com/samuraisatoshi/ukar)
#   DOCS_REF  Branch or tag for raw assets and root docs (default: main)
set -euo pipefail

DRY_RUN=0
if [ "${1:-}" = "--dry-run" ]; then
  DRY_RUN=1
elif [ "$#" -gt 0 ]; then
  echo "Usage: bash scripts/sync-wiki.sh [--dry-run]" >&2
  exit 2
fi

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"
DOCS_DIR="${REPO_ROOT}/docs"

WIKI_URL="${WIKI_URL:-https://github.com/samuraisatoshi/ukar.wiki.git}"
REPO_URL="${REPO_URL:-https://github.com/samuraisatoshi/ukar}"
DOCS_REF="${DOCS_REF:-main}"
RAW_BASE="https://raw.githubusercontent.com/samuraisatoshi/ukar/${DOCS_REF}/docs/assets"
BLOB_BASE="${REPO_URL}/blob/${DOCS_REF}"

need() {
  command -v "$1" >/dev/null 2>&1 || {
    echo "FATAL: required command not found: $1" >&2
    exit 1
  }
}
need git
need python3

WORK_DIR="$(mktemp -d)"
STAGE_DIR="${WORK_DIR}/stage"
CLONE_DIR="${WORK_DIR}/wiki"
trap 'rm -rf "${WORK_DIR}"' EXIT
mkdir -p "${STAGE_DIR}"

# Stage top-level docs/*.md (excluding internal migration plans) and rewrite links for GitHub Wiki.
python3 - "${DOCS_DIR}" "${STAGE_DIR}" "${RAW_BASE}" "${BLOB_BASE}" <<'PYEOF'
import os
import re
import sys

docs_dir, stage_dir, raw_base, blob_base = sys.argv[1:5]
excluded = {"EP-107-oracle-migration-plan.md"}
root_docs = (
    "README.md",
    "README.pt-BR.md",
    "INSTALL.md",
    "INSTALL_LLM.md",
    "SETUP-GUIDE.md",
    "LICENSE",
    "COMMERCIAL-LICENSE.md",
    "NOTICE",
    "CHANGELOG.md",
)
root_docs_re = re.compile(
    r"\]\((?:\.\./)?(" + "|".join(re.escape(name) for name in root_docs) + r")(#[^)\s]*)?\)"
)
src_asset_re = re.compile(r'src="(?:\./)?(?:docs/)?assets/([^"]+)"')
md_asset_re = re.compile(r"\]\((?:\./)?(?:docs/)?assets/([^)\s]+)\)")
local_doc_re = re.compile(r"\]\((?:\./)?(?:docs/)?([A-Za-z0-9._-]+)\.md(#[^)\s]*)?\)")
leading_slash_doc_re = re.compile(r"\]\(/([A-Za-z0-9._-]+)(#[^)\s]*)?\)")

staged_names = set()
for entry in sorted(os.listdir(docs_dir)):
    if not entry.endswith(".md") or entry in excluded:
        continue
    src_path = os.path.join(docs_dir, entry)
    if os.path.isfile(src_path):
        staged_names.add(entry[:-3])

def rewrite_markdown(text: str) -> str:
    text = src_asset_re.sub(lambda m: f'src="{raw_base}/{m.group(1)}"', text)
    text = md_asset_re.sub(lambda m: f"]({raw_base}/{m.group(1)})", text)
    text = root_docs_re.sub(
        lambda m: f"]({blob_base}/{m.group(1)}{m.group(2) or ''})", text
    )

    def replace_doc_link(match: re.Match) -> str:
        slug, anchor = match.group(1), match.group(2) or ""
        if slug in staged_names:
            return f"]({slug}{anchor})"
        return match.group(0)

    text = local_doc_re.sub(replace_doc_link, text)
    return leading_slash_doc_re.sub(replace_doc_link, text)

count = 0
for entry in sorted(os.listdir(docs_dir)):
    if not entry.endswith(".md") or entry in excluded:
        continue
    src_path = os.path.join(docs_dir, entry)
    if not os.path.isfile(src_path):
        continue
    with open(src_path, "r", encoding="utf-8") as fh:
        content = fh.read()
    rewritten = rewrite_markdown(content)
    dst_path = os.path.join(stage_dir, entry)
    with open(dst_path, "w", encoding="utf-8") as fh:
        fh.write(rewritten)
    count += 1

sidebar = """### Home
- [Home](Home)

### Getting Started
- [Install](Install)
- [Workspaces](Workspaces)
- [Configuration](Configuration)
- [Doctor](Doctor)

### Daily Workflows & Portability
- [Dev Best Practices](Dev-Best-Practices)
- [Workspace Portability](Workspace-Portability)
- [Oracle](Oracle)
- [Legacy Codebase Bootstrap](Legacy-Codebase-Bootstrap)

### Software Factory, Swarm & Comparisons
- [Ontology Memory and Drift](Ontology-Memory-and-Drift)
- [Software Factory Swarm](Software-Factory-Swarm)
- [Ukar vs. pstack](Comparison-pstack)
- [Multi-MCP](Multi-MCP)
- [A2A](A2A)
- [Remote Tailscale MCP](Remote-Tailscale-MCP)

### Architecture, Formal Specs & Decisions
- [Architecture](Architecture)
- [Topology](Topology)
- [Decisions](Decisions)
- [Roadmap](Roadmap)

### Operations & Distribution
- [IaC & Deploy](IaC-Deploy)
- [Distribution](Distribution)
- [Viewer](Viewer)
- [Development](Development)
"""
with open(os.path.join(stage_dir, "_Sidebar.md"), "w", encoding="utf-8") as fh:
    fh.write(sidebar)

print(f"[sync-wiki] staged {count} pages + _Sidebar.md")
PYEOF

# Verify every staged markdown file is non-empty.
STAGED_COUNT=0
for file in "${STAGE_DIR}"/*.md; do
  if [ ! -s "${file}" ]; then
    echo "FATAL: staged file is empty: ${file}" >&2
    exit 1
  fi
  STAGED_COUNT=$((STAGED_COUNT + 1))
done

if [ "${DRY_RUN}" -eq 1 ]; then
  echo "[sync-wiki] dry-run complete (${STAGED_COUNT} files verified):"
  ls -1 "${STAGE_DIR}" | sed 's/^/  - /'
  exit 0
fi

if ! git clone --depth 1 "${WIKI_URL}" "${CLONE_DIR}" >/dev/null 2>&1; then
  cat >&2 <<EOF
[sync-wiki] ERROR: could not clone ${WIKI_URL}.
If the Wiki has not been initialized yet, create the first page once at:
  ${REPO_URL}/wiki/_new
Then run:
  bash scripts/sync-wiki.sh
EOF
  exit 1
fi

cp "${STAGE_DIR}"/*.md "${CLONE_DIR}/"
cd "${CLONE_DIR}"

if [ -z "$(git status --porcelain)" ]; then
  echo "[sync-wiki] Wiki is already up to date."
  exit 0
fi

git add -A
git commit -m "docs(wiki): sync ${DOCS_REF} documentation pages"
git push origin HEAD
echo "[sync-wiki] Published ${STAGED_COUNT} Wiki files to ${WIKI_URL}."
