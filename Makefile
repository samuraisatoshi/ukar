# ukar-core — build & quality targets. Pure Go, CGO_ENABLED=0.
APP      := ukar-core
PKG      := ./cmd/ukar-core
VERSION  ?= dev
LDFLAGS  := -s -w -X main.version=$(VERSION)
export CGO_ENABLED := 0

UKAR_PG_DSN ?= postgres://ukar:ukar@localhost:5432/ukar?sslmode=disable
export UKAR_PG_DSN

# Dry-run release validation defaults (non-publishing). Override per environment.
DRYRUN_VERSION  ?= 0.0.0-dryrun
DRYRUN_VER      := $(patsubst v%,%,$(DRYRUN_VERSION))
DRYRUN_BASE_URL ?= https://github.com/samuraisatoshi/ukar/releases/download/v$(DRYRUN_VER)

.PHONY: build build-web build-all release package verify-package-spa deploy dry-run clean test test-race vet tidy run db-up db-down db-reset db-migrate tool-depth entropy-scan vault-index mcp-catalog harness-compile harness-check

## mcp-catalog: regenerate internal/infra/mcphttp/catalog/tool-catalog.json from ukar-mcp
mcp-catalog:
	cd ukar-mcp && npm run export-catalog

## harness-compile: compile canonical harness trees under harness/ from catalog and templates
harness-compile:
	node scripts/compile-harnesses.mjs

## harness-check: verify checked-in harness/ trees match canonical sources (fails on drift)
harness-check:
	node scripts/compile-harnesses.mjs --check

## tool-depth: generate tool shallowness report at docs/tool-depth-report.md
tool-depth:
	go run -mod=mod ./scripts/tool-depth/ --out docs/tool-depth-report.md

## entropy-scan: scan codebase for entropy signals and create sidetasks
entropy-scan:
	go run -mod=mod ./scripts/entropy-scan/ --out docs/entropy-report.md

## vault-index: index all obsidian-vault/**/*.md into RAG namespace=vault
vault-index:
	go run -mod=mod ./scripts/vault-index/ --root . --workspace UKAR

## build-web: compile the ukar-web Vite+Lit SPA into internal/infra/webui/spa/
build-web:
	cd ukar-web && npm run build

## build: build for the host platform into ./dist (run build-web first for SPA)
build:
	go build -trimpath -ldflags="$(LDFLAGS)" -o dist/$(APP) $(PKG)

## build-all: build SPA then cross-compile every Go target via build.sh
build-all: build-web
	./build.sh $(VERSION)

## release: build the self-contained release archives via scripts/package.sh
release: package

## package: build the self-contained per-OS archives (bin+migrate+mcp+config+installers+docs+checksums) via scripts/package.sh.
## The script compiles and verifies the SPA itself (npm ci) and refuses a dirty tree; do not run build-web first.
package:
	bash scripts/package.sh --version $(VERSION)

## verify-package-spa: smoke-test the web console in the host archive (needs UKAR_VERIFY_PG_DSN, a THROWAWAY database; see --help)
verify-package-spa:
	bash scripts/verify-package-spa.sh

## dry-run: exercise the full release packaging + manifest-render path WITHOUT
## publishing — cross-compile, archive+checksum, render brew/winget manifests,
## then run the offline render conformance test. Validates the release path
## continuously instead of only at tag time.
dry-run:
	bash scripts/package.sh --version v$(DRYRUN_VER)
	VERSION=$(DRYRUN_VER) BASE_URL=$(DRYRUN_BASE_URL) bash packaging/render.sh
	bash packaging/render_test.sh

## test: run all tests
test:
	go test -mod=mod ./...

## test-race: run all tests with the Go race detector. Use this (not `test`)
## when your change touches goroutines, channels, or state shared across
## goroutines — `test` alone won't catch a data race even if one exists.
## Not the default because -race has real overhead (slower, ~10x memory)
## across this whole monorepo; there's no CI here to enforce it, so remember
## to run it deliberately for concurrency-sensitive changes.
test-race:
	go test -mod=mod -race ./...

## vet: static checks
vet:
	go vet -mod=mod ./...

## tidy: sync go.mod/go.sum
tidy:
	go mod tidy

## run: start ukar-core locally with all required env vars (requires built binary, Postgres, and Ollama)
run:
	./dev/run.sh

## clean: remove build artifacts
clean:
	rm -rf dist

## db-up: start local Postgres+pgvector (persistent named volume)
db-up:
	./dev/db.sh up

## db-down: stop+remove the container, keep the data volume
db-down:
	./dev/db.sh down

## db-reset: remove the container AND its data volume (DESTRUCTIVE)
db-reset:
	./dev/db.sh reset

## db-migrate: apply embedded migrations to the running database
db-migrate:
	go run ./cmd/ukar-migrate up

.PHONY: lsp-servers
## lsp-servers: Instala LSP servers para análise poliglota
lsp-servers:
	@bash scripts/install-lsp-servers.sh

## deploy: publish dist/release/ to Azure Artifacts Universal Packages (requires az CLI + azure-devops ext)
deploy:
	bash scripts/deploy.sh --version $(VERSION)

## npm-packages: generate platform npm packages from dist/ (run make package first)
npm-packages:
	chmod +x packaging/package-npm.sh
	./packaging/package-npm.sh $(VERSION)
