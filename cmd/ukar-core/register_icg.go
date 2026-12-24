package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"

	depapp "github.com/samuraisatoshi/ukar/internal/app/deploy"
	iacapp "github.com/samuraisatoshi/ukar/internal/app/iac"
	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/infra/gcp"
	icghttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/icg"
	icginfra "github.com/samuraisatoshi/ukar/internal/infra/icg"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
)

// registerICG wires the ICG (Infrastructure Config Graph) domain into the HTTP mux.
// W1: 11 entity/type/gate tools. W2: 6 policy/compliance tools. W3: 3 assessment tools.
// W4: template engine, codegen, plan, deploy-script-gen. W5-1/2/3/4: test suite.
func registerICG(ctx context.Context, deps coreDeps, mux *http.ServeMux) {
	// CD-ICG-AUTOCOMMIT-DECORATOR: every ICG mutation dirties its env; a single
	// background worker (started below, after svc exists) coalesces dirty envs
	// into one icg.snapshot-export each, instead of committing on every write.
	dirtyTracker := postgres.NewSnapshotDirtyTracker(deps.icgStore)
	decoratedStore := postgres.NewSnapshottingStore(deps.icgStore, dirtyTracker)
	decoratedPolicyStore := postgres.NewSnapshottingPolicyStore(deps.icgPolicyStore, dirtyTracker)

	svc := icgapp.NewService(decoratedStore, decoratedPolicyStore)
	svc.SetEventStore(deps.icgEventStore) // EP-113: audit trail sink for mutations
	// CD-ICG-MCP-CORRECTION-SURFACE: removals and type changes dirty their env like any write.
	svc.SetCorrectionStore(postgres.NewSnapshottingCorrectionStore(postgres.NewPgICGCorrectionStore(deps.pool), deps.icgStore, dirtyTracker))
	deps.icgSvcRef.Set(svc) // CD-DEPLOY-MANIFEST-RETIRE: the retire of a manifest removes its entity with this service
	// EP-ICG-LIVE-CMDB: icg.entity-refresh-status pulls live Cloud Run config.
	svc.SetLiveStatusReader(gcp.NewCloudRunLiveStatusReader())
	// CD-ICG-SNAPSHOT-EXPORT-RESTORE: icg.snapshot-export publishes to the
	// mapped workspace's own repo (icg.env-workspace-link), never ukar-core's.
	svc.SetSnapshotPublisher(icginfra.NewGitPublisher(postgres.NewWorkspaceRootResolver(deps.wsRepo)))
	// The tracker's export call needs svc, which needs the tracker (via the
	// decorators above) — SetExportFn breaks that cycle. Started as its own
	// goroutine: exactly one worker per process, for this tracker's lifetime.
	dirtyTracker.SetExportFn(func(ctx context.Context, workspaceID, env string) error {
		_, err := svc.ExportSnapshot(ctx, workspaceID, env)
		return err
	})
	go dirtyTracker.Run(ctx)
	// CD-1114: load codegen templates from config/icg-templates into the DB so
	// icg.codegen-compile can render (best-effort; missing dir is non-fatal).
	tmplDir := os.Getenv("UKAR_ICG_TEMPLATES_DIR")
	if tmplDir == "" {
		tmplDir = "config/icg-templates"
	}
	if err := icgapp.SeedTemplatesFromDir(ctx, deps.icgStore, tmplDir); err != nil {
		slog.Warn("icg: seed codegen templates skipped", "dir", tmplDir, "err", err)
	}
	handlers := icghttp.NewICGHandlers(svc, deps.workspaceID)
	// CD-SHARED-RESOURCE-REGISTRY: a derivação lê manifests e registry do
	// workspace pedido e escreve APENAS no grafo — nunca em cloud.
	handlers.SetConsumerDerivation(func(ws string) icghttp.ConsumerDeriver {
		return icgapp.NewConsumerDerivationService(svc, icgConsumptionSource{
			manifests: depapp.NewManifestService(
				depapp.ManifestPorts{Manifests: postgres.NewPgDeployManifestRepo(deps.pool, ws)}, deps.clock),
			configs: iacapp.NewConfigService(
				iacapp.ConfigPorts{Config: postgres.NewPgIaCConfigRepo(deps.pool, ws)}, deps.clock),
		})
	})
	handlers.Register(mux)
	tmplHandlers := icghttp.NewICGTemplateHandlers(svc, deps.workspaceID)
	tmplHandlers.Register(mux)
	codegenHandlers := icghttp.NewICGCodegenHandlers(svc, deps.workspaceID)
	codegenHandlers.Register(mux)
	planHandlers := icghttp.NewICGPlanHandlers(svc, deps.workspaceID)
	planHandlers.Register(mux)
	deployHandlers := icghttp.NewICGDeployScriptHandlers(svc, deps.workspaceID)
	deployHandlers.Register(mux)
	graphTestHandlers := icghttp.NewICGGraphTestHandlers(svc, deps.workspaceID)
	graphTestHandlers.Register(mux)
	generatedTestHandlers := icghttp.NewICGGeneratedTestHandlers(svc, deps.workspaceID)
	generatedTestHandlers.Register(mux)
	driftHandlers := icghttp.NewICGDriftHandlers(svc, deps.workspaceID)
	driftHandlers.Register(mux)
	policyTestHandlers := icghttp.NewICGPolicyTestHandlers(svc)
	policyTestHandlers.Register(mux)
	// CD-ICG-VIEWER-GRAPH-EXPORT: CMDB-style visual export — icg.graph-view-export
	// (disk) + GET /ui/icg-graph (live).
	graphExportHandlers := icghttp.NewICGGraphExportHandlers(svc, deps.wsRepo, deps.workspaceID)
	graphExportHandlers.Register(mux)
	icgapp.StartAssessmentTicker(ctx, svc)
}
