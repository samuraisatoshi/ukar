package main

import (
	"net/http"
	"os"
	"path/filepath"

	"github.com/samuraisatoshi/ukar/internal/app/guidefactory"
	domaininference "github.com/samuraisatoshi/ukar/internal/domain/inference"
	"github.com/samuraisatoshi/ukar/internal/infra/chunker"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
	infselect "github.com/samuraisatoshi/ukar/internal/infra/inference"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

// registerGuideFactory wires the 5 oracle.guide-factory-* endpoints
// (GF-T04) using the declaratively configured guide_factory role.
// If the role is unconfigured, generation fails closed with ErrNotConfigured.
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
	modelName, _ := infselect.ResolveRoleModel(domaininference.RoleGuideFactory)
	llm := infselect.SelectRole(domaininference.RoleGuideFactory)
	generator := guidefactory.NewDraftGenerator(llm, modelName)
	queue := guidefactory.NewReviewQueue(postgres.NewPgOracleGuideDraftRepo(deps.pool), chunker.NewOracleChunker())
	pipeline := guidefactory.NewPipeline(collector, generator, queue)

	httpapi.NewGuideFactoryHandlers(pipeline, queue).Register(mux)
}
