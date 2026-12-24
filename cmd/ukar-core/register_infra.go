package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"

	appbroker "github.com/samuraisatoshi/ukar/internal/app/broker"
	catalogapp "github.com/samuraisatoshi/ukar/internal/app/catalog"
	appcontract "github.com/samuraisatoshi/ukar/internal/app/contract"
	depapp "github.com/samuraisatoshi/ukar/internal/app/deploy"
	ewapp "github.com/samuraisatoshi/ukar/internal/app/eventworkflow"
	iacapp "github.com/samuraisatoshi/ukar/internal/app/iac"
	ibomapp "github.com/samuraisatoshi/ukar/internal/app/ibom"
	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	rbacapp "github.com/samuraisatoshi/ukar/internal/app/rbac"
	runbookapp "github.com/samuraisatoshi/ukar/internal/app/runbook"
	vaultapp "github.com/samuraisatoshi/ukar/internal/app/vault"
	vaultcompress "github.com/samuraisatoshi/ukar/internal/app/vaultcompress"
	vaultdedup "github.com/samuraisatoshi/ukar/internal/app/vaultdedup"
	wsapp "github.com/samuraisatoshi/ukar/internal/app/workspace"
	"github.com/samuraisatoshi/ukar/internal/domain/cloudprovider"
	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/iac"
	"github.com/samuraisatoshi/ukar/internal/domain/ibom"
	icgdomain "github.com/samuraisatoshi/ukar/internal/domain/icg"
	terraformdomain "github.com/samuraisatoshi/ukar/internal/domain/terraform"
	"github.com/samuraisatoshi/ukar/internal/infra/azuread"
	"github.com/samuraisatoshi/ukar/internal/infra/cloud"
	gcpinfra "github.com/samuraisatoshi/ukar/internal/infra/gcp"
	gcpadapter "github.com/samuraisatoshi/ukar/internal/infra/gcpadapter"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
	brokerhttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/broker"
	infselect "github.com/samuraisatoshi/ukar/internal/infra/inference"
	deployhttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/deploy"
	iachttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/iac"
	vaulthttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/vault"
	ibominfra "github.com/samuraisatoshi/ukar/internal/infra/ibom"
	"github.com/samuraisatoshi/ukar/internal/infra/ollama"
	"github.com/samuraisatoshi/ukar/internal/infra/postgres"
	rbacinfra "github.com/samuraisatoshi/ukar/internal/infra/rbacinfra"
	"github.com/samuraisatoshi/ukar/internal/infra/terraform"
	vaultinfra "github.com/samuraisatoshi/ukar/internal/infra/vault"
)

// iacConfigGateAdapter wraps PgIaCConfigRepo to satisfy deployhttp.IaCConfigChecker.
// It is used to gate manifest mutations on governance entries in the IaC registry.
type iacConfigGateAdapter struct{ repo *postgres.PgIaCConfigRepo }

func (a *iacConfigGateAdapter) HasEntry(ctx context.Context, name, env string) (bool, error) {
	_, err := a.repo.Get(ctx, name, iac.ConfigEnv(env))
	if errors.Is(err, iac.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// icgConfigResolverAdapter wraps an ICG app service to satisfy
// deployhttp.ConfigResolver (EP-115 W5): it exposes graph-derived config values
// and the infra-derived key catalog to the deploy preflight without coupling the
// deploy HTTP layer to the ICG domain.
// workspaceID is fixed (not per-request) because deployhttp.ConfigResolver
// is wired as a single global field, not a per-workspace factory (unlike
// ParamRegistryFactory/SharedResourceFactory below) — a pre-existing gap in
// the deploy handler, out of scope for CD-ICG-WORKSPACE-ID-MANDATORY.
type icgConfigResolverAdapter struct {
	svc         *icgapp.Service
	workspaceID string
}

func (a *icgConfigResolverAdapter) ResolveConfig(ctx context.Context, env string) (map[string]string, []string, error) {
	res, err := a.svc.ResolveConfig(ctx, a.workspaceID, env)
	if err != nil {
		return nil, nil, err
	}
	return res.Resolved, res.Unresolved, nil
}

func (a *icgConfigResolverAdapter) CatalogKeys() []string {
	sources := icgdomain.WellKnownValueSources()
	keys := make([]string, 0, len(sources))
	for _, s := range sources {
		keys = append(keys, s.Key)
	}
	return keys
}

// icgGraphMetadataSink writes observed live config back into ICG entity metadata
// (EP-115 W1b). It resolves the entity by (env, type, name), MERGES the observed
// fields into the existing metadata, and persists via UpdateEntity. A missing
// entity is a no-op skip — reconcile only annotates what is already declared.
// workspaceID is fixed for the same reason as icgConfigResolverAdapter above.
type icgGraphMetadataSink struct {
	svc         *icgapp.Service
	workspaceID string
}

func (a *icgGraphMetadataSink) MergeEntityMetadata(ctx context.Context, env, entityType, name string, fields map[string]string) (bool, error) {
	ents, err := a.svc.ListEntities(ctx, a.workspaceID, env, entityType, "")
	if err != nil {
		return false, err
	}
	var target *icgdomain.Entity
	for i := range ents {
		if ents[i].Name == name {
			target = &ents[i]
			break
		}
	}
	if target == nil {
		return false, nil
	}
	merged := map[string]any{}
	if len(target.Metadata) > 0 {
		if err := json.Unmarshal(target.Metadata, &merged); err != nil {
			return false, err
		}
	}
	for k, v := range fields {
		merged[k] = v
	}
	raw, err := json.Marshal(merged)
	if err != nil {
		return false, err
	}
	if _, err := a.svc.UpdateEntity(ctx, a.workspaceID, target.ID, icgdomain.Entity{Metadata: raw}); err != nil {
		return false, err
	}
	return true, nil
}

// relationConsumerAdapter implements appcontract.ConsumerAnalyzer via a
// REVERSE domain-map relation query (CD-CONTRACT-C2, review finding from
// CD-CONTRACT-C1): Query(ctx, ws, "to:"+fqn) returns edges pointing AT fqn;
// each edge's From is a consumer of fqn. This is the opposite direction of
// dmapp.ImpactService (which walks from_fqn->To, i.e. what fqn depends on) —
// using that here would silently invert the gate's semantics. Depth is fixed
// at the direct edge (no transitive traversal): a contract's consumer is
// whoever calls it directly, not everything further downstream.
type relationConsumerAdapter struct{ relations domainmap.RelationQuerier }

func (a *relationConsumerAdapter) Consumers(ctx context.Context, workspaceID, fqn string) ([]string, error) {
	rels, err := a.relations.Query(ctx, workspaceID, "to:"+fqn)
	if err != nil {
		return nil, err
	}
	consumers := make([]string, 0, len(rels))
	for _, rel := range rels {
		consumers = append(consumers, rel.From)
	}
	return consumers, nil
}

// contractGateAdapter wraps appcontract.WorkspaceGateService to satisfy
// deployhttp.ContractGateSvc without coupling the HTTP layer to app/contract's
// concrete GateDecision type (CD-CONTRACT-C2).
type contractGateAdapter struct {
	svc *appcontract.WorkspaceGateService
}

func (a *contractGateAdapter) CheckWorkspace(ctx context.Context, ownerWorkspaceID string) ([]deployhttp.ContractGateFinding, error) {
	findings, err := a.svc.CheckWorkspace(ctx, ownerWorkspaceID)
	if err != nil {
		return nil, err
	}
	out := make([]deployhttp.ContractGateFinding, 0, len(findings))
	for _, f := range findings {
		out = append(out, deployhttp.ContractGateFinding{
			ContractID:       f.ContractID,
			Decision:         string(f.Decision),
			ConsumerCount:    f.ConsumerCount,
			SuggestedVersion: f.SuggestedVersion,
			Plan:             f.Plan,
		})
	}
	return out, nil
}

// iacDomainGateAdapter wraps PgIaCDomainRepo to satisfy httpapi.IaCDomainChecker.
// It gates terraform resource mutations on IaC domain registration.
type iacDomainGateAdapter struct{ repo *postgres.PgIaCDomainRepo }

func (a *iacDomainGateAdapter) DomainExists(ctx context.Context, name string) (bool, error) {
	_, err := a.repo.Get(ctx, name)
	if errors.Is(err, iac.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

func registerInfra(ctx context.Context, deps coreDeps, mux *http.ServeMux) {
	pool := deps.pool
	workspaceID := deps.workspaceID
	clock := deps.clock

	// IaC
	iacInspector := terraform.NewTerraformInspector(terraform.Config{})
	iacHandlers := iachttp.NewIaCHandlers(iachttp.IaCDeps{
		ConfigFactory: func(ws string) iachttp.IaCConfigSvc {
			return iacapp.NewConfigService(
				iacapp.ConfigPorts{Config: postgres.NewPgIaCConfigRepo(pool, ws)}, clock)
		},
		DomainFactory: func(ws string) iachttp.IaCDomainSvc {
			return iacapp.NewDomainService(
				iacapp.DomainPorts{Domains: postgres.NewPgIaCDomainRepo(pool, ws)}, clock)
		},
		DriftFactory: func(ws string) iachttp.IaCDriftSvc {
			return iacapp.NewDriftService(iacapp.DriftPorts{
				Domains:   postgres.NewPgIaCDomainRepo(pool, ws),
				Inspector: iacInspector,
				Drifts:    postgres.NewPgIaCDriftRepo(pool, ws),
			}, clock)
		},
		ApplyFactory: func(ws string) iachttp.IaCApplySvc {
			return iacapp.NewApplyService(iacapp.ApplyPorts{
				Domains: postgres.NewPgIaCDomainRepo(pool, ws),
				Drifts:  postgres.NewPgIaCDriftRepo(pool, ws),
			}, clock)
		},
		Viz: iacapp.NewVizService(),
		CatalogFactory: func(ws string) iachttp.CatalogSvc {
			return catalogapp.NewCatalogService(catalogapp.CatalogPorts{
				Repo: postgres.NewPgCatalogRepo(pool, ws),
			})
		},
		BootWorkspaceID: workspaceID,
		SecretSeederFactory: func(project string) iachttp.IaCSecretSeeder {
			s, err := gcpinfra.NewGcpSecretSeeder(project)
			if err != nil {
				return nil
			}
			return s
		},
		ParamSeederFactory: func(project string) iachttp.IaCParamSeeder {
			p, err := gcpinfra.NewGcpParamSeeder(project)
			if err != nil {
				return nil
			}
			return p
		},
	})

	// Catalog — canonical source of truth for env vars, secrets, parameters, credentials, deps
	catalogHandlers := iachttp.NewCatalogHandlers(iachttp.CatalogDeps{
		CatalogFactory: func(ws string) iachttp.CatalogSvc {
			return catalogapp.NewCatalogService(catalogapp.CatalogPorts{
				Repo: postgres.NewPgCatalogRepo(pool, ws),
			})
		},
		BootWorkspaceID: workspaceID,
	})

	// Deploy
	// Manifests are scoped per request to the governance workspace (EP-117 W0):
	// a component resolves to its parent orchestrator, so shared deployment config
	// lives at the orchestrator level while remaining authored by the component.
	// The boot-scoped repo below still backs Reconcile/ReverseEngineer (orchestrator
	// ops) and the fallback Manifest service.
	govScoper := wsapp.NewGovernanceScopeResolver(deps.wsRepo)
	manifestFactory := func(scope string) deployhttp.DeployManifestSvc {
		return depapp.NewManifestService(manifestPortsFor(deps, scope), clock)
	}
	deployManifestRepo := postgres.NewPgDeployManifestRepo(pool, workspaceID)
	deployPipelineRepo := postgres.NewPgDeployPipelineRepo(pool, workspaceID)
	deployGateRepo := postgres.NewPgDeployGateRepo(pool)
	cloudReconciler := cloud.NewCloudReconciler(cloud.Config{})
	// Shared ICG service for deploy↔CMDB integration (EP-115 W4/W1b): value-source
	// resolution (preflight) and reverse-engineer reconcile write-back.
	icgSvc := icgapp.NewService(deps.icgStore, deps.icgPolicyStore)
	liveConfigReader := gcpinfra.NewGcpLiveConfigReader()
	reverseEng := depapp.NewReverseEngineerService(deployManifestRepo, liveConfigReader)
	reverseEng.SetGraphSink(&icgGraphMetadataSink{svc: icgSvc, workspaceID: workspaceID})
	reverseEng.SetRuntimeNaming(workspaceRuntimeNaming{ws: deps.wsRepo, scope: workspaceID})
	// Per-request-scoped reverse-engineer (CD-DEPLOY-REVENG-WS-SCOPE): scans must
	// audit the manifests of the caller's GOVERNANCE scope (component→orchestrator,
	// same scoping as ManifestFactory above), filtered by the EP-117 read authority
	// (CanRead) so a component never receives sibling services' env-key inventory.
	// Reader and ICG sink are stateless and shared; only the manifest repo varies.
	reverseEngFactory := func(requestor, scope string) deployhttp.DeployReverseEngineerSvc {
		repo := deployhttp.NewAuthzManifestReadRepo(postgres.NewPgDeployManifestRepo(pool, scope), requestor, scope)
		s := depapp.NewReverseEngineerService(repo, liveConfigReader)
		s.SetGraphSink(&icgGraphMetadataSink{svc: icgSvc, workspaceID: scope})
		s.SetRuntimeNaming(workspaceRuntimeNaming{ws: deps.wsRepo, scope: scope})
		return s
	}
	// deploy.runbook-compile (CD-DEPLOY-RUNBOOK-COMPILER W1-05): per-request
	// compile+persist. runtime_prefix / runtime_name_overrides and the cloud
	// project registry are resolved from the SCOPE workspace at call time; the
	// compiled runbook is registered in the scope workspace via the existing
	// runbook engine (type=deployment, versioned upsert, no-op on same content).
	deployRunbookStore := postgres.NewPgRunbookStore(pool)
	runbookCompileFactory := func(requestor, scope string) deployhttp.DeployRunbookCompileSvc {
		repo := deployhttp.NewAuthzManifestReadRepo(postgres.NewPgDeployManifestRepo(pool, scope), requestor, scope)
		return &runbookCompileScopeAdapter{
			ws:        deps.wsRepo,
			requestor: requestor,
			scope:     scope,
			manifests: repo,
			registry:  runbookapp.NewService(deployRunbookStore, deployRunbookStore),
		}
	}
	// deploy.preflight cloud checks (CD-DEPLOY-PREFLIGHT-CLOUD W2-02): per-request
	// port + env→project resolver; drift via the read-only reverse-engineer audit
	// (never the apply-style reconciler — preflight must not mutate cloud).
	cloudPreflightFactory := newCloudPreflightFactory(pool, deps.wsRepo, liveConfigReader)
	// Shared gate service: the deploy.gate-* surface and the W2-03 preflight
	// gate recorder are the same instance (same repo, same clock).
	deployGateSvc := depapp.NewGateService(depapp.GatePorts{Gates: deployGateRepo}, clock)
	// Contract evolution-gate (CD-CONTRACT-C2): reuses the canonical contract
	// repos and EvolutionGateService (C1) as an optional, non-blocking
	// deploy_preflight check. Repos are cheap/stateless (pool-backed), built
	// again here rather than threaded through registerContract to keep each
	// register* function self-contained.
	contractGateSvc := appcontract.NewWorkspaceGateService(
		postgres.NewPgContractRepository(pool),
		postgres.NewPgContractDependentRepository(pool),
		&relationConsumerAdapter{relations: postgres.NewPgRelationRepo(pool)},
	)
	deployHandlers := deployhttp.NewDeployHandlers(deployhttp.DeployDeps{
		Manifest:        depapp.NewManifestService(depapp.ManifestPorts{Manifests: deployManifestRepo}, clock),
		ManifestFactory: manifestFactory,
		Workspaces:      govScoper,
		BootWorkspaceID: workspaceID,
		Notifier:        logConsumerNotifier{},
		Pipeline:        depapp.NewPipelineService(depapp.PipelinePorts{Pipelines: deployPipelineRepo, Gates: deployGateRepo}, clock),
		Gate:            deployGateSvc,
		Reconcile:       depapp.NewReconcileService(cloudReconciler, deployManifestRepo, clock),
		Gen:             depapp.NewGenerationService(),
		Viz:             depapp.NewVizService(),
		Shell:           depapp.NewShellGenerator(depapp.NewGraphBuilder()),
		Graph:           depapp.NewGraphBuilder(),
		Log:             depapp.NewPipelineService(depapp.PipelinePorts{Pipelines: deployPipelineRepo, Gates: deployGateRepo}, clock),
		ManifestChanges: newManifestChangeLog(deps.icgEventStore), // CD-DEPLOY-MANIFEST-SET-SA: audit trail of set-sa and remove-sa
		IaCConfig:       &iacConfigGateAdapter{repo: postgres.NewPgIaCConfigRepo(pool, workspaceID)},
		IaCConfigFactory: func(ws string) deployhttp.IaCConfigChecker {
			return &iacConfigGateAdapter{repo: postgres.NewPgIaCConfigRepo(pool, ws)}
		},
		ReverseEngineer:        reverseEng,
		ReverseEngineerFactory: reverseEngFactory,
		RunbookCompileFactory:  runbookCompileFactory,
		Config:                 &icgConfigResolverAdapter{svc: icgSvc, workspaceID: workspaceID},
		ContractGate:           &contractGateAdapter{svc: contractGateSvc},
		CloudPreflightFactory:  cloudPreflightFactory,
		PreflightGate:          deployGateSvc,
		RequiredEnv:            appcontract.NewRequiredEnvService(postgres.NewPgContractRepository(pool)),
		Ladder:                 workspacePromotionLadder{ws: deps.wsRepo},
		ParamRegistryFactory: func(ws string) deployhttp.ParamRegistryUpserter {
			return paramRegistryAdapter{svc: iacapp.NewConfigService(
				iacapp.ConfigPorts{Config: postgres.NewPgIaCConfigRepo(pool, ws)}, clock)}
		},
		SharedResourceFactory: func(ws string) deployhttp.SharedResourceSource {
			// CD-ICG-WORKSPACE-ID-MANDATORY: o grafo de infra agora é
			// isolado por workspace (antes compartilhado globalmente por
			// env) — ws vem do mesmo escopo de leitura de manifests já
			// aplicado no handler.
			return sharedResourceAdapter{svc: icgSvc, workspaceID: ws}
		},
		SecretSourceFactory: func(ws string) deployhttp.SecretSourceCatalog {
			return secretSourceAdapter{svc: iacapp.NewConfigService(
				iacapp.ConfigPorts{Config: postgres.NewPgIaCConfigRepo(pool, ws)}, clock)}
		},
		ParamReferenceFactory: func(ws string) deployhttp.ParamReferenceCatalog {
			return paramReferenceAdapter{svc: iacapp.NewConfigService(
				iacapp.ConfigPorts{Config: postgres.NewPgIaCConfigRepo(pool, ws)}, clock)}
		},
		WorkspaceExistence: wsExistenceAdapter{ws: deps.wsRepo},
	})

	// IBOM
	gcpProject := os.Getenv(cloudprovider.GCPProjectEnvVar)
	var ibomVerifiers []ibom.InfraVerifier
	if gcpProject != "" {
		if gcpV, err := gcpinfra.NewGcpInfraVerifier(gcpProject); err == nil {
			ibomVerifiers = append(ibomVerifiers, gcpV)
		}
	}
	ibomScanner := ibominfra.NewGcpCodeScanner()
	ibomManifest := &ibomapp.NoopManifestReader{}
	ibomHandlers := httpapi.NewIbomHandlers(httpapi.IbomDeps{
		BOM:      ibomapp.NewBillOfMaterialsService(ibomScanner, ibomManifest),
		Verify:   ibomapp.NewInfraVerifyService(ibomManifest, ibomVerifiers),
		Deps:     ibomapp.NewServiceDepsService(ibomScanner, ibomManifest),
		Port:     ibomapp.NewPortValidateService(ibomManifest),
		WorkRoot: os.Getenv("UKAR_WORKSPACE_ROOT"),
	})

	// GCP provisioning (optional — needs ADC + GOOGLE_CLOUD_PROJECT)
	var gcpProvisioning cloudprovider.ProvisioningService
	if gcpProject != "" {
		if prov, perr := gcpadapter.NewGCPProvisioningAdapter(ctx); perr == nil {
			gcpProvisioning = prov
		} else {
			deps.logger.Warn("gcp provisioning disabled: adapter init failed", "err", perr)
		}
	} else {
		deps.logger.Info("gcp provisioning disabled: GOOGLE_CLOUD_PROJECT not set")
	}
	gcpToolsHandlers := httpapi.NewGCPToolsHandlers(httpapi.GCPToolsDeps{
		Provisioning: gcpProvisioning,
		RegionAdvise: gcpadapter.NewGCPRegionAdvisorAdapter(),
		MultiCloud:   gcpadapter.NewMultiCloudRegionAdvisor(),
	})

	// Event workflow
	ewHandlers := brokerhttp.NewEventWorkflowHandlers(brokerhttp.EventWorkflowDeps{
		Show:        ewapp.NewShowService(),
		Validate:    ewapp.NewValidateService(),
		TopicAdd:    ewapp.NewTopicAddService(),
		SubAdd:      ewapp.NewSubscriptionAddService(),
		SessionSpec: ewapp.NewSessionSpecService(),
		Diff:        ewapp.NewDiffService(deps.logger),
		WorkRoot:    os.Getenv("UKAR_WORKSPACE_ROOT"),
		Log:         deps.logger,
	})

	// RBAC (optional — needs AZURE_TENANT_ID + AZURE_DEVOPS_PAT)
	var rbacSvc *rbacapp.RbacService
	identityAdapter, identityErr := azuread.NewAzureADIdentityAdapter(azuread.RealAzCliRunner{}, nil)
	policyStore, storeErr := rbacinfra.NewFilePolicyStore(nil)
	if identityErr == nil && storeErr == nil {
		if svc, err := rbacapp.NewRbacService(policyStore, identityAdapter); err == nil {
			rbacSvc = svc
		} else {
			deps.logger.Warn("rbac: service init failed", "err", err)
		}
	} else {
		deps.logger.Info("rbac: disabled — AZURE_TENANT_ID or AZURE_DEVOPS_PAT not configured")
	}
	rbacHandlers := httpapi.NewRbacHandlers(rbacDeps(rbacSvc))

	// Vault (VAULT_BASE_PATH required)
	vaultBasePath := os.Getenv("VAULT_BASE_PATH")
	if vaultBasePath == "" {
		deps.logger.Error("VAULT_BASE_PATH is required")
		os.Exit(1)
	}
	vaultRepo, vaultErr := vaultinfra.NewFilesystemVaultRepository(vaultBasePath)
	if vaultErr != nil {
		deps.logger.Error("vault: failed to initialise repository", "err", vaultErr)
		os.Exit(1)
	}
	vaultSvc := vaultapp.NewVaultService(vaultRepo)
	vaultRootResolver := postgres.NewWorkspaceRootResolver(deps.wsRepo)
	vaultHandlers := vaulthttp.NewVaultHandlers(vaulthttp.VaultDeps{Svc: vaultSvc}).
		WithWorkspaceRoots(vaultRootResolver)
	vaultNavHandlers := vaulthttp.NewVaultNavigationHandlers(vaultSvc).
		WithWorkspaceRoots(vaultRootResolver)
	vaultCompressHandlers := vaulthttp.NewVaultCompressHandlers(vaultSvc)

	// Vault compress async: S1 (deterministic) + S2 (LLM narrative judge) +
	// confirm-gated apply — CT-COMPRESS-2. Fully separate from the synchronous
	// vault.compress-folder above, which stays unchanged.
	//
	// Git-backup requires VAULT_BASE_PATH to be inside a git working tree —
	// true for this dev repo's own vault, false for every packaged install
	// (CD-VAULT-GITBACKUP-FATAL-FRESH-INSTALL: the distributed package never
	// ships a git-initialised vault). This must never block boot: only
	// vault_compress/vault_dedup's apply stage need it, nothing else does.
	vaultGitBackup := resolveVaultGitBackup(ctx, vaultBasePath, deps.logger)
	narrativeJudge := vaultcompress.NewNarrativeJudge(infselect.SelectReasoner())
	compressJobs := vaultcompress.NewCompressJobManager(vaultSvc, deps.cardRepo, narrativeJudge, clock)
	compressApplier := vaultcompress.NewApplier(compressJobs, vaultSvc, vaultSvc, vaultGitBackup)
	vaultCompressAsyncHandlers := vaulthttp.NewVaultCompressAsyncHandlers(compressJobs, compressApplier)

	// Vault dedup async: mechanical engine (structural confirmation, never
	// embedding-only) + optional two-tier LLM judgment for needs_judgment
	// pairs + confirm-gated apply — CT-DEDUP-2. Reuses vaultGitBackup (same
	// committer vault_compress's apply uses, above) so both apply paths
	// share one git-root resolution.
	dedupEngine := vaultdedup.NewEngine(deps.ragSvc, 0)
	dedupLister := postgres.NewVaultChunkLister(deps.pool)
	var dedupJudge vaultdedup.Judge
	if os.Getenv("OLLAMA_URL") != "" {
		dedupOllamaClient := ollama.NewClient()
		triageModel := os.Getenv("OLLAMA_DEDUP_TRIAGE_MODEL")
		if triageModel == "" {
			triageModel = "granite4.1:3b"
		}
		dedupJudge = vaultdedup.NewLLMJudge(
			ollama.NewLocalInferenceForModel(dedupOllamaClient, triageModel),
			ollama.NewReasoningInference(dedupOllamaClient),
		)
	}
	dedupJobs := vaultdedup.NewDedupJobManager(dedupLister, dedupEngine, dedupJudge, nil)
	vaultDedupHandlers := vaulthttp.NewVaultDedupHandlers(dedupJobs, vaultSvc, vaultGitBackup)

	// Broker handlers (inline: metrics + replay)
	brokerMetrics := appbroker.NewBrokerMetrics()
	brokerReplay := appbroker.NewReplayService(deps.brokerDLQ, deps.brokerEngine, clock)

	// Terraform HCL — registry-first gate via iacDomainGateAdapter
	terraformHCLHandlers := httpapi.NewTerraformHCLHandlers(httpapi.TerraformHCLDeps{
		Svc:       terraformdomain.NewTerraformService(terraform.NewHCLRepository()),
		IaCDomain: &iacDomainGateAdapter{repo: postgres.NewPgIaCDomainRepo(pool, workspaceID)},
	})

	iacHandlers.Register(mux)
	catalogHandlers.Register(mux)
	terraformHCLHandlers.Register(mux)
	deployHandlers.Register(mux)
	ibomHandlers.Register(mux)
	gcpToolsHandlers.Register(mux)
	ewHandlers.Register(mux)
	rbacHandlers.Register(mux)
	vaultHandlers.Register(mux)
	vaultNavHandlers.Register(mux)
	vaultCompressHandlers.Register(mux)
	vaultCompressAsyncHandlers.Register(mux)
	vaultDedupHandlers.Register(mux)
	brokerhttp.NewBrokerHandlers(deps.brokerEngine, brokerReplay, brokerMetrics, clock).Register(mux)
}
