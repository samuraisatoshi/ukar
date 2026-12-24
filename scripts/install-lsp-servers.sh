#!/usr/bin/env bash
# install-lsp-servers.sh — instala LSP servers para o UKAR (idempotente)
# Uso: ./scripts/install-lsp-servers.sh
set -euo pipefail

GREEN='\033[0;32m'; YELLOW='\033[1;33m'; RED='\033[0;31m'; NC='\033[0m'
ok()   { echo -e "${GREEN}  ✓${NC} $1"; }
skip() { echo -e "${YELLOW}  ↷${NC} $1 (já instalado)"; }
warn() { echo -e "${YELLOW}  ⚠${NC} $1"; }
fail() { echo -e "${RED}  ✗${NC} $1"; }

OS="$(uname -s)"

install_if_missing() {
  local name="$1"; shift
  if command -v "$name" &>/dev/null; then skip "$name"; return; fi
  echo "  → instalando $name..."
  if "$@"; then ok "$name"; else fail "$name (erro na instalação)"; fi
}

echo "=== UKAR LSP Servers ==="
echo "OS: $OS"
echo ""

# Go → gopls (pin to a specific stable version to avoid supply-chain surprises)
install_if_missing gopls go install golang.org/x/tools/gopls@v0.17.1

# TypeScript/JavaScript → typescript-language-server (pinned)
install_if_missing typescript-language-server npm install -g typescript-language-server@4.3.3 typescript@5.4.5

# Python → pyright (pinned)
install_if_missing pyright-langserver npm install -g pyright@1.1.399

# Rust → rust-analyzer (via rustup preferido; brew como fallback no macOS)
if command -v rust-analyzer &>/dev/null; then
  skip "rust-analyzer"
elif command -v rustup &>/dev/null; then
  echo "  → instalando rust-analyzer via rustup..."
  rustup component add rust-analyzer && ok "rust-analyzer" || fail "rust-analyzer"
elif [ "$OS" = "Darwin" ] && command -v brew &>/dev/null; then
  echo "  → instalando rust-analyzer via brew (rustup ausente)..."
  brew install rust-analyzer && ok "rust-analyzer" || fail "rust-analyzer"
else
  warn "rust-analyzer: instale rustup (https://rustup.rs) e rode 'rustup component add rust-analyzer'"
fi

# Dart → dart (vem com o SDK Flutter ou dart-sdk standalone)
if command -v dart &>/dev/null; then
  skip "dart (language-server built-in)"
elif [ "$OS" = "Darwin" ] && command -v brew &>/dev/null; then
  echo "  → instalando dart-sdk via brew..."
  brew install dart-sdk && ok "dart" || warn "dart: instale manualmente — https://dart.dev/get-dart"
elif [ "$OS" = "Linux" ] && command -v apt-get &>/dev/null; then
  echo "  → instalando dart via apt..."
  sudo apt-get install -y dart && ok "dart" || warn "dart: instale manualmente — https://dart.dev/get-dart"
else
  warn "dart: instale o Dart SDK (https://dart.dev/get-dart) ou Flutter SDK"
fi


# C / C++ → clangd (ships with LLVM)
if command -v clangd &>/dev/null; then
  skip "clangd"
elif [ "$OS" = "Darwin" ] && command -v brew &>/dev/null; then
  echo "  → instalando llvm (clangd) via brew..."
  brew install llvm && ok "clangd (llvm)" || fail "clangd"
  warn "clangd: adicione ao PATH — export PATH=\"\$(brew --prefix llvm)/bin:\$PATH\""
elif [ "$OS" = "Linux" ] && command -v apt-get &>/dev/null; then
  echo "  → instalando clangd via apt..."
  sudo apt-get install -y clangd && ok "clangd" || fail "clangd"
else
  warn "clangd: instale manualmente — https://clangd.llvm.org/installation"
fi

# C# → csharp-ls
install_if_missing csharp-ls dotnet tool install -g csharp-ls

# Java → eclipse.jdt.ls (requer JDK 17+)
if command -v jdtls &>/dev/null; then
  skip "eclipse.jdt.ls"
elif [ "$OS" = "Darwin" ] && command -v brew &>/dev/null; then
  echo "  → instalando jdtls via brew..."
  brew install jdtls && ok "eclipse.jdt.ls" || warn "eclipse.jdt.ls: instale manualmente — https://github.com/eclipse-jdtls/eclipse.jdt.ls"
elif [ "$OS" = "Linux" ] && command -v apt-get &>/dev/null; then
  warn "eclipse.jdt.ls: instale via https://github.com/eclipse-jdtls/eclipse.jdt.ls/releases (requer JDK 17+)"
else
  warn "eclipse.jdt.ls: instale manualmente — https://github.com/eclipse-jdtls/eclipse.jdt.ls/releases"
fi


# Swift → sourcekit-lsp (nome opaco: sem "swift" no binário)
if command -v sourcekit-lsp &>/dev/null; then
  skip "sourcekit-lsp (swift)"
elif [ "$OS" = "Darwin" ]; then
  warn "sourcekit-lsp: instale Xcode Command Line Tools (xcode-select --install)"
else
  warn "sourcekit-lsp (swift): no Linux requer build manual — https://github.com/swiftlang/sourcekit-lsp"
fi

# bash/shell → bash-language-server
install_if_missing bash-language-server npm install -g bash-language-server

# Terraform/HCL → terraform-ls (pinned)
if command -v terraform-ls &>/dev/null; then
  skip "terraform-ls"
elif [ "$OS" = "Darwin" ] && command -v brew &>/dev/null; then
  echo "  → instalando terraform-ls via brew..."
  brew tap hashicorp/tap 2>/dev/null || true
  brew install hashicorp/tap/terraform-ls && ok "terraform-ls" || fail "terraform-ls"
elif [ "$OS" = "Linux" ] && command -v apt-get &>/dev/null; then
  warn "terraform-ls: adicione o repo HashiCorp e instale terraform-ls=0.35.0"
else
  warn "terraform-ls: instale manualmente — https://github.com/hashicorp/terraform-ls/releases/tag/v0.35.0"
fi

# YAML → yaml-language-server (pinned)
install_if_missing yaml-language-server npm install -g yaml-language-server@1.15.0

# JSON → vscode-json-languageserver via vscode-langservers-extracted (pinned)
install_if_missing vscode-json-languageserver npm install -g vscode-langservers-extracted@4.10.0

# TOML → taplo
if command -v taplo &>/dev/null; then
  skip "taplo"
elif [ "$OS" = "Darwin" ] && command -v brew &>/dev/null; then
  echo "  → instalando taplo via brew..."
  brew install taplo && ok "taplo" || fail "taplo"
elif command -v cargo &>/dev/null; then
  echo "  → instalando taplo via cargo..."
  cargo install taplo-cli && ok "taplo" || fail "taplo"
else
  warn "taplo: instale via cargo ou brew — https://taplo.tamasfe.dev"
fi

# Dockerfile → dockerfile-language-server (pinned)
install_if_missing docker-langserver npm install -g dockerfile-language-server-nodejs@0.13.0

echo ""
echo "=== Concluído ==="
