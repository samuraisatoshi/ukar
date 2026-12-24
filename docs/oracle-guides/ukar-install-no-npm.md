title: ukar install no npm guide
namespace: oracle
tags: [ukar-install, azure-artifacts, ukar-packages, binaries, corporate-machines]
domain: patterns
search_phrases:
  - ukar install no npm azure artifacts ukar-packages binary corporate machines
  - ukar install go binary platform darwin linux windows ukar-core setup
  - ukar install errors 401 unauthorized EBADPLATFORM permission denied chmod

## ukar-install-no-npm

Ukar distributes npm-scoped packages on Azure Artifacts feed `ukar-packages` (organization `example-org`, project `IA`). Registry: `https://npm.pkg.github.com/`.

`ukar-core` is a static, self-contained Go binary. Machines without Node.js can run the native executable alone.

Five platform packages exist at version `0.2.1`:

- `@ukar/ukar-core-darwin-arm64`
- `@ukar/ukar-core-darwin-x64`
- `@ukar/ukar-core-linux-x64`
- `@ukar/ukar-core-linux-arm64`
- `@ukar/ukar-core-win32-x64`

Each package contains only the binary under `bin/` (`bin/ukar-core`, or `bin/ukar-core.exe` on Windows).

The meta-package `@ukar/ukar` `0.2.1` selects the matching package via `optionalDependencies` with `os`/`cpu` gates in `package.json`. Its `postinstall.js` puts `ukar-core` on `PATH`, configures MCP servers in `~/.claude.json`, and installs `@ukar/ukar-mcp`.

After installation, run `ukar-core setup`.

## ukar-install-no-npm-windows

On Windows, the platform package is `@ukar/ukar-core-win32-x64` (`os` `win32`, `cpu` `x64`). Its `bin` points to `./bin/ukar-core.exe`.

With `npm`, run:

```bash
npm install -g @ukar/ukar --registry https://npm.pkg.github.com/
```

That runs `postinstall.js` and configures `~/.claude.json` automatically.

Without `npm`, download the `@ukar/ukar-core-win32-x64@0.2.1` tarball from the `ukar-packages` feed. Extract `bin/ukar-core.exe`. Add the folder to the session `PATH` with `$env:PATH += ";.\bin"`. Run `.\ukar-core.exe` without Node.js.

## ukar-install-no-npm-az-cli

Feed `ukar-packages` requires Azure DevOps authentication. Run `az login` for organization `example-org`, or store a Personal Access Token in `.npmrc` for the feed registry.

Once authenticated, run `npm install -g @ukar/ukar --registry .../_packaging/ukar-packages/npm/registry/` on any platform. `npm` selects the matching `os`/`cpu` package automatically (`darwin-arm64`, `darwin-x64`, `linux-x64`, `linux-arm64`, or `win32-x64`).

On Linux and macOS, manually extracted binaries lack execute permission. Run `chmod +x bin/ukar-core`.

If the default account cannot access project `IA`, run `az login --tenant <tenant>`.

## when-to-use-ukar-install-no-npm

Use the direct platform binary when the machine lacks `npm` or Node.js. This fits CI/CD without JavaScript toolchains and minimal containers.

Choose this path when you only run Ukar and do not edit source code. It skips the full dev setup.

Developers who need MCP hot-reload should run `npm install -g @ukar/ukar` from `ukar-packages`. Its `postinstall.js` updates `~/.claude.json` and installs `@ukar/ukar-mcp`.

In dev checkouts with a Go toolchain, `start-ukar.sh` rebuilds the local binary with `go build -mod=mod`. You do not need a package.

## errors-ukar-install-no-npm

- **401 Unauthorized** from `ukar-packages`: Azure DevOps session expired. Run `az login` or refresh the PAT in `.npmrc`.
- **npm `EBADPLATFORM`** or missing binary: wrong platform package. `package.json` `os`/`cpu` gates reject mismatched `@ukar/ukar-core-<platform>` packages. Pick the package for your OS and CPU.
- **`permission denied`** on Linux or macOS after manual extraction: missing execute bit. Run `chmod +x bin/ukar-core`.
- **Missing configuration**: run `ukar-core setup` to create `~/.ukar/config.yaml` before first start.
