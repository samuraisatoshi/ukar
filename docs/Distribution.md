# Distribution & Install (`EP-006`, `EP-DIST-CI-01`)

`ukar-core` ships as **one pure-Go binary per platform** (`CGO_ENABLED=0`, `-trimpath`).
`scripts/package.sh` builds the web SPA, cross-compiles all five targets, bundles `ukar-mcp`, packs all six compiled harness trees, checks shipped script imports, and writes `SHA256SUMS`.
GitHub Actions automates verification (`.github/workflows/ci.yml`) and release packaging (`.github/workflows/release.yml`) on `v*` tags.

> See [Multi-MCP](./Multi-MCP.md) for Streamable HTTP profiles and stdio fallback bundles.
> See [Remote-Tailscale-MCP](./Remote-Tailscale-MCP.md) for remote agent access over Tailscale.

## Release Artifacts

Each tagged release (`vX.Y.Z`) builds and attaches seven assets:

| File | Contents |
|------|----------|
| `ukar-vX.Y.Z-mac-apple-silicon.tar.gz` | macOS arm64 binaries, MCP bundles, scripts, `pre-push`, `harness/`, docs |
| `ukar-vX.Y.Z-mac-intel.tar.gz` | macOS amd64 binaries, MCP bundles, scripts, `pre-push`, `harness/`, docs |
| `ukar-vX.Y.Z-linux-x86_64.tar.gz` | Linux amd64 binaries, MCP bundles, scripts, `pre-push`, `harness/`, docs |
| `ukar-vX.Y.Z-linux-arm64.tar.gz` | Linux arm64 binaries, MCP bundles, scripts, `pre-push`, `harness/`, docs |
| `ukar-vX.Y.Z-windows.zip` | Windows amd64 binaries, MCP bundles, scripts, `pre-push`, `harness/`, docs |
| `ukar-harnesses-vX.Y.Z.tar.gz` | Standalone compiled harness reference trees for all six harnesses |
| `SHA256SUMS` | SHA-256 checksums for every archive listed above |

## Install via Homebrew

On macOS and Linux, install Ukar from the official Homebrew tap:

```bash
brew tap samuraisatoshi/tap
brew install samuraisatoshi/tap/ukar
```

The formula installs `ukar-core`, `ukar-migrate`, `ukar-install`, license files, and compiled harness trees under `pkgshare/harness`.
Upgrade later with `brew upgrade samuraisatoshi/tap/ukar`.

## Manual Download and Checksum Verification

Download the archive for your platform and `SHA256SUMS` from the GitHub Releases page of the repository.

```bash
# macOS / Linux
shasum -a 256 -c SHA256SUMS --ignore-missing
tar -xzf ukar-vX.Y.Z-mac-apple-silicon.tar.gz
./ukar-vX.Y.Z-mac-apple-silicon/bin/ukar-core --version
```

```powershell
# Windows
Get-FileHash ukar-vX.Y.Z-windows.zip -Algorithm SHA256
```

Compare the output hash against the matching line in `SHA256SUMS`.

## Local Packaging

Run the packager locally from a clean, committed tree:

```bash
# Host platform only (fast verification)
bash scripts/package.sh --host-only --version vX.Y.Z

# All five platforms plus standalone harness bundle
make package VERSION=vX.Y.Z
```

`scripts/package.sh` enforces these fail-closed checks:
- Refuses a dirty working tree (unless `--allow-dirty` is passed for local dry-runs).
- Verifies the tracked SPA placeholder at `HEAD` stays neutral and restores it on exit.
- Verifies every built Go binary matches the `toolchain` line in `go.mod`.
- Runs `scripts/verify-shipped-imports.mjs` on every staged archive.
- Runs `node scripts/compile-harnesses.mjs --check` before bundling `ukar-harnesses-<version>.tar.gz`.

## Automated GitHub Workflows

- **CI (`.github/workflows/ci.yml`)**: Runs on pushes and pull requests to `main` and `release/**`. Executes harness drift/compiler/registrar checks, `ukar-mcp` build and Vitest suite, embedded catalog drift check, `go vet`, scoped Go unit/architecture tests, `scripts/public-hygiene-gate.sh --strict`, and checksum-verified Gitleaks `v8.24.2`.
- **Release (`.github/workflows/release.yml`)**: Runs on `v*` tags and manual `workflow_dispatch` dry-runs. Repeats the full verification job, runs `scripts/package.sh --version <version>`, validates `SHA256SUMS` and all seven assets, uploads workflow artifacts, and publishes or updates the GitHub Release idempotently (tags only).

## Release Branch Governance and Rollback

Ukar uses a Linux-kernel `N`/`N-1` sliding release window configured in `.ukar/release-policy.yaml`:
- Keep `main`, the current minor branch (`release/vN`), and the previous minor branch (`release/v(N-1)`) active.
- Retire `release/v(N-2)` after `vN` is live and verified.
- Keep Git tags immutable. When a tagged commit fails CI or needs a fix, ship a new patch tag (`vX.Y.(Z+1)`) rather than moving an existing tag.
- Push protected branches and tags through `release.push` (or pass `ukar-core preflight` via `scripts/hooks/pre-push`).
- Keep the previous live binary under `~/.ukar/releases/ukar-core-v<prev>` for instant symlink rollback.

## Security

- Store no secrets, Tailscale hostnames/IPs, or personal home paths in the repository or release assets.
- `scripts/public-hygiene-gate.sh --strict`, `leak_guard`, and Gitleaks block leaks before publication.
- Consumers verify integrity independently with `SHA256SUMS`.

## Source Installers and Package Managers

Cross-platform source installers (`scripts/install-macos.sh`, `scripts/install-linux.sh`, `scripts/install.ps1`, and `cmd/ukar-install`) configure Postgres 16 + pgvector, Ollama, `tlc-rs`, MCP registration, and governance hooks.

Homebrew (`packaging/brew/ukar.rb.tmpl`, `packaging/brew/ukar-core.rb.tmpl`) and winget (`packaging/winget/`) templates match the exact GitHub Releases asset names.
`packaging/render.sh` fills `@VERSION@`, `@BASE_URL@`, and SHA-256 digests from `SHA256SUMS`.
`packaging/render_test.sh` checks the rendered manifests in CI for Ruby syntax and forbidden tap constructs.
The `samuraisatoshi/homebrew-tap` repository publishes `Formula/ukar.rb` for `brew install samuraisatoshi/tap/ukar`.
No public winget submission is published yet.
