package main

import (
	"net/http"
	"os"
	"path/filepath"

	"github.com/samuraisatoshi/ukar/internal/app/guidefactory"
	"github.com/samuraisatoshi/ukar/internal/infra/chunker"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
	"github.com/samuraisatoshi/ukar/internal/infra/ollama"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

// guideFactoryDraftModel is the LLM DraftGenerator pins every guide draft to
// (EP-106 Wave 3, GF-T02/T04) — a larger cloud model than the default
// reasoning/simple models because drafting an oracle guide is a one-shot,
// low-frequency, quality-sensitive task, not a hot path.
const guideFactoryDraftModel = "gpt-oss:120b-cloud"

// registerGuideFactory wires the 5 oracle.guide-factory-* endpoints
// (GF-T04): PgOracleGuideDraftRepo (migration 0123) against deps.pool;
// GroundingCollector scanning the real Go handler tree (internal/infra/httpapi,
// same convention the type's own doc comment documents) and the real MCP TS
// tool tree (ukar-mcp/src/tools); DraftGenerator built on
// ollama.NewLocalInferenceForModel(deps.ollamaClient, ...) — REUSING the
// exact *ollama.Client instance buildCoreDeps already created for
// deps.embedder (core_deps.go), never opening a second Ollama
// connection/cooldown-state tracker; and ReviewQueue against the real
// chunker.NewOracleChunker(), the same chunker deps.ragSvc itself indexes
// approved guides with (WithOracleChunker in core_deps.go).
func registerGuideFactory(deps coreDeps, mux *http.ServeMux) {
	goRoot := os.Getenv("UKAR_GUIDEFACTORY_GO_ROOT")
	tsRoot := os.Getenv("UKAR_GUIDEFACTORY_TS_ROOT")
	repoRoot := os.Getenv("REPO_ROOT")
	if goRoot == "" || tsRoot == "" {
		base := repoRoot
		if base == "" {
			base, _ = os.Getwd()
		}
		if goRoot == "" {
			goRoot = filepath.Join(base, "internal", "infra", "httpapi")
		}
		if tsRoot == "" {
			tsRoot = filepath.Join(base, "ukar-mcp", "src", "tools")
		}
	}

	collector := guidefactory.NewGroundingCollector(goRoot, tsRoot)
	llm := ollama.NewLocalInferenceForModel(deps.ollamaClient, guideFactoryDraftModel)
	generator := guidefactory.NewDraftGenerator(llm, guideFactoryDraftModel)
	queue := guidefactory.NewReviewQueue(postgres.NewPgOracleGuideDraftRepo(deps.pool), chunker.NewOracleChunker())
	pipeline := guidefactory.NewPipeline(collector, generator, queue)

	httpapi.NewGuideFactoryHandlers(pipeline, queue).Register(mux)
}
