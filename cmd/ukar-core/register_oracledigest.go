package main

import (
	"net/http"
	"os"
	"path/filepath"

	"github.com/samuraisatoshi/ukar/internal/app/oracledigest"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
	infselect "github.com/samuraisatoshi/ukar/internal/infra/inference"
)

// registerOracleDigest wires oracle.digest-generate (CD-ORACLE-DIGEST-
// GENERATOR): oracledigest.DigestService on ollama.NewLocalInference(deps.
// ollamaClient) -- the default simple/cheap model (llama3.2-tier), matching
// its own "token-heavy, low-complexity tasks" classification, and reusing
// the exact *ollama.Client instance buildCoreDeps already created (same
// reuse pattern as registerGuideFactory, never opening a second Ollama
// connection/cooldown-state tracker). guidesDir resolution mirrors
// oracle.ReindexService's: $UKAR_ORACLE_GUIDES_PATH, then $REPO_ROOT/docs/
// oracle-guides, then cwd/docs/oracle-guides.
func registerOracleDigest(deps coreDeps, mux *http.ServeMux) {
	guidesDir := os.Getenv("UKAR_ORACLE_GUIDES_PATH")
	if guidesDir == "" {
		if root := os.Getenv("REPO_ROOT"); root != "" {
			guidesDir = filepath.Join(root, "docs", "oracle-guides")
		}
	}
	if guidesDir == "" {
		wd, _ := os.Getwd()
		guidesDir = filepath.Join(wd, "docs", "oracle-guides")
	}

	llm := infselect.SelectCompleter()
	svc := oracledigest.NewDigestService(llm)
	backfill := oracledigest.NewBackfillService(svc, guidesDir)
	httpapi.NewOracleDigestHandlers(svc, backfill, guidesDir).Register(mux)
}
