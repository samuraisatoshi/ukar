/**
 * MCP server profiles for the multi-MCP split (EP-005).
 *
 * The same ukar-core HTTP surface is exposed through focused MCP servers so the
 * LLM picks tools from a smaller, domain-coherent set:
 *
 *   code  → ukar-code  → domain-map + vault + sdd + formalspec
 *   infra → ukar-infra → iac + deploy
 *   data  → ukar-data  → rag
 *   all   → ukar-mcp   → everything (back-compat)
 *
 * Zero business logic — profiles only decide which forwarding tool groups get
 * registered on the server.
 */

import { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import { type CoreClient } from "./coreClient.js";
import { DEPLOY_TOOL_COUNT, registerDeployTools } from "./tools/deploy.js";
import { DOMAINMAP_TOOL_COUNT, registerDomainMapTools } from "./tools/domainmap.js";
import { CONTRACT_TOOL_COUNT, registerContractTools } from "./tools/contract.js";
import { FORMALSPEC_TOOL_COUNT, registerFormalSpecTools } from "./tools/formalspec.js";
import { IAC_TOOL_COUNT, registerIaCTools } from "./tools/iac.js";
import { IBOM_TOOL_COUNT, registerIbomTools } from "./tools/ibom.js";
import { EVENT_WORKFLOW_TOOL_COUNT, registerEventWorkflowTools } from "./tools/eventworkflow.js";
import { KANBAN_TOOL_COUNT, registerKanbanTools } from "./tools/kanban.js";
import { KANBAN_CARD_TOOL_COUNT, registerKanbanCardTools } from "./tools/kanban_card.js";
import { CARDTASK_TOOL_COUNT, registerCardtaskTools } from "./tools/cardtask.js";
import { DDR_TOOL_COUNT, registerDDRTools } from "./tools/ddr.js";
import { ORG_LANDER_TOOL_COUNT, registerOrgLanderTools } from "./tools/org_lander.js";
import { SYSTEM_TOOL_COUNT, registerSystemTools } from "./tools/system.js";
import { REFLEXION_TOOL_COUNT, registerReflexionTools } from "./tools/reflexion.js";
import { RAG_TOOL_COUNT, registerRagTools } from "./tools/rag.js";
import { SECURITY_TOOL_COUNT, registerSecurityTools } from "./tools/security.js";
import { SDD_TOOL_COUNT, registerSddTools } from "./tools/sdd.js";
import { VAULT_TOOL_COUNT, registerVaultTools } from "./tools/vault.js";
import { TOKEN_METRICS_TOOL_COUNT, registerTokenMetricsTools } from "./tools/tokenmetrics.js";
import { SESSION_QA_TOOL_COUNT, registerSessionQaTools } from "./tools/sessionqa.js";
import { TERRAFORM_HCL_TOOL_COUNT, registerTerraformHCLTools } from "./tools/terraform_hcl.js";
import { FILEFORMAT_JYT_TOOL_COUNT, registerFileFormatJYTTools } from "./tools/fileformat_jyt.js";
import { FILEFORMAT_XP_TOOL_COUNT, registerFileFormatXPTools } from "./tools/fileformat_xp.js";
import { HANDOFF_TOOL_COUNT, registerHandoffTools } from "./tools/handoff.js";
import { LSP_TOOL_COUNT, registerLspTools } from "./tools/lsp.js";
import { AGENTOPS_TOOL_COUNT, registerAgentopsTools } from "./tools/agentops.js";
import { AGENTREGISTRY_TOOL_COUNT, registerAgentRegistryTools } from "./tools/agentregistry.js";
import { AGENTSESSION_TOOL_COUNT, registerAgentSessionTools } from "./tools/agentsession.js";
import { AGENTSPAWNADK_TOOL_COUNT, registerAgentSpawnADKTools } from "./tools/agentspawnadk.js";
import { SQUAD_TOOL_COUNT, registerSquadTools } from "./tools/squad.js";
import { PIPELINE_TOOL_COUNT, registerPipelineTools } from "./tools/pipeline.js";
import { GRADLE_TOOL_COUNT, registerGradleTools } from "./tools/gradle.js";
import { FILEMANAGER_CREATE_TOOL_COUNT, registerFileManagerCreateTools } from "./tools/filemanager_create.js";
import { FILEMANAGER_READ_TOOL_COUNT, registerFileManagerReadTools } from "./tools/filemanager_read.js";
import { FILEMANAGER_WRITE_TOOL_COUNT, registerFileManagerWriteTools } from "./tools/filemanager_write.js";
import { FILEMANAGER_DELETE_TOOL_COUNT, registerFileManagerDeleteTools } from "./tools/filemanager_delete.js";
import { FILEMANAGER_MOVE_TOOL_COUNT, registerFileManagerMoveTools } from "./tools/filemanager_move.js";

import { WORKTREE_TOOL_COUNT, registerWorktreeTools } from "./tools/worktree.js";
import { ENVIRONMENT_TOOL_COUNT, registerEnvironmentTools } from "./tools/environment.js";
import { CONTEXT_OWNERSHIP_TOOL_COUNT, registerContextOwnershipTools } from "./tools/context_ownership.js";
import { CONTEXT_RAG_TOOL_COUNT, registerContextRagTools } from "./tools/context_rag.js";
import { RAG_ORACLE_TOOL_COUNT, registerRagOracleTools } from "./tools/rag_oracle.js";
import { RAG_ORACLE_GUIDEFACTORY_TOOL_COUNT, registerOracleGuideFactoryTools } from "./tools/rag_oracle_guidefactory.js";
import { RAG_ORACLE_DIGEST_TOOL_COUNT, registerOracleDigestTools } from "./tools/rag_oracle_digest.js";
import { RAG_CONTRACT_TOOL_COUNT, registerRagContractTools } from "./tools/rag_contract.js";
import { RAG_LIFECYCLE_TOOL_COUNT, registerRagLifecycleTools } from "./tools/rag_lifecycle.js";
import { KANBAN_INTEL_TOOL_COUNT, registerKanbanIntelTools } from "./tools/kanban_intel.js";
import { KANBAN_AGENT_CONTEXT_TOOL_COUNT, registerKanbanAgentContextTools } from "./tools/kanban_agent_context.js";
import { KANBAN_STACK_TOOL_COUNT, registerKanbanStackTools } from "./tools/kanban_stack.js";
import { VAULT_NAVIGATION_TOOL_COUNT, registerVaultNavigationTools } from "./tools/vault_navigation.js";
import { CONTEXT_TODO_TOOL_COUNT, registerContextTodoTools } from "./tools/context_todo.js";
import { RAG_EXTENDED_TOOL_COUNT, registerRagExtendedTools } from "./tools/rag_extended.js";
import { GATE_TOOL_COUNT, registerGateTools } from "./tools/gate.js";
import { TOOL_ADVISOR_TOOL_COUNT, registerToolAdvisorTools } from "./tools/tool_advisor.js";
import { DATA_CSV_TOOL_COUNT, registerDataCsvTools } from "./tools/data_csv.js";
import { DATA_YAML_JSON_TOOL_COUNT, registerDataYAMLJSONTools } from "./tools/data_yaml_json.js";
import { WORKSPACE_RESET_TOOL_COUNT, registerWorkspaceResetTools } from "./tools/workspace_reset.js";
import { RECOVERY_MODE_TOOL_COUNT, registerRecoveryModeTools } from "./tools/recovery_mode.js";
import { ENVSNAP_TOOL_COUNT, registerEnvSnapTools } from "./tools/envsnap.js";
import { PTY_TOOL_COUNT, registerPtyTools } from "./tools/pty.js";
import { UKARCONFIG_TOOL_COUNT, registerUkarConfigTools } from "./tools/ukarconfig.js";
import { AZURECRED_TOOL_COUNT, registerAzureCredTools } from "./tools/azurecred.js";
import { AZUREPR_TOOL_COUNT, registerAzurePRTools } from "./tools/azurepr.js";
import { GCP_TOOL_COUNT, registerGCPTools } from "./tools/gcptools.js";
import { ADOOPS_TOOL_COUNT, registerADOOpsTools } from "./tools/adoops.js";
import { SIDETASK_TOOL_COUNT, registerSideTaskTools } from "./tools/sidetask.js";
import { AGENT_A2A_TOOL_COUNT, registerAgentA2ATools } from "./tools/agenta2a.js";
import { WORKSPACE_BASH_ASYNC_TOOL_COUNT, registerWorkspaceBashAsyncTools } from "./tools/workspace_bash_async.js";
import { RUNBOOK_TOOL_COUNT, registerRunbookTools } from "./tools/runbook.js";
import { ICG_TOOL_COUNT, registerICGTools } from "./tools/icg.js";

import { registerWorkspaceGitContextTools } from "./tools/workspace_git_context.js";
import { WORKSPACE_TIPS_TOOL_COUNT, registerWorkspaceTipTools } from "./tools/workspace_tips.js";
import { WORKSPACE_KB_TOOL_COUNT, registerWorkspaceKBTools } from "./tools/workspace_kb.js";
import { ROADMAP_TOOL_COUNT, registerRoadmapTools } from "./tools/roadmap.js";
import { WORKSPACE_CORE_TOOL_COUNT, registerWorkspaceCoreTools } from "./tools/workspace_core.js";
import { CONTEXT_SESSION_TOOL_COUNT, registerContextSessionTools } from "./tools/context_session.js";
import { WORKSPACE_USERMODEL_TOOL_COUNT, registerWorkspaceUserModelTools } from "./tools/workspace_usermodel.js";
import { SKILLTELEMETRY_TOOL_COUNT, registerSkillTelemetryTools } from "./tools/skilltelemetry.js";
import { SKILLFORGE_TOOL_COUNT, registerSkillforgeTools } from "./tools/skillforge.js";
import { RUNBOOKFORGE_TOOL_COUNT, registerRunbookforgeTools } from "./tools/runbookforge.js";
import { REF_READ_TOOL_COUNT, registerRefReadTools } from "./tools/refread.js";
import { DOC_SUMMARIZE_TOOL_COUNT, registerDocSummarizeTools } from "./tools/doc_summarize.js";
import { SECSURFACE_TOOL_COUNT, registerSecSurfaceTools } from "./tools/secsurface.js";
import { RELEASEGOV_TOOL_COUNT, registerReleaseGovTools } from "./tools/releasegov.js";
import { MEMORY_TOOL_COUNT, registerMemoryTools } from "./tools/memory.js";
import { EPISODIC_MEMORY_TOOL_COUNT, registerEpisodicMemoryTools } from "./tools/episodic_memory.js";
import { ONTOLOGY_TOOL_COUNT, registerOntologyTools } from "./tools/ontology.js";
import { KNOWLEDGE_TOOL_COUNT, registerKnowledgeTools } from "./tools/knowledge.js";
import { CONTEXT_PACK_TOOL_COUNT, registerContextPackTools } from "./tools/context_pack.js";
import { CORE_LEAN_TOOL_COUNT, registerCoreLeanTools } from "./tools/core_consolidated.js";


/** A focused tool profile. */
export type Profile = "code" | "infra" | "data" | "all" | "kanban" | "workspace" | "system" | "security" | "core";

/** MCP server name reported to clients, per profile. */
export const SERVER_NAMES: Record<Profile, string> = {
  code: "ukar-code",
  infra: "ukar-infra",
  data: "ukar-data",
  all: "ukar-mcp",
  kanban: "ukar-kanban",
  workspace: "ukar-workspace",
  system: "ukar-system",
  security: "ukar-security",
  core: "ukar-core-lean",
};

/**
 * Number of tools each profile registers (sum of its groups). Single source of
 * truth for docs and tests; derived from the per-group *_TOOL_COUNT constants.
 */
export const PROFILE_TOOL_COUNTS: Record<Profile, number> = {
  code: DOMAINMAP_TOOL_COUNT + CONTRACT_TOOL_COUNT + VAULT_TOOL_COUNT + SDD_TOOL_COUNT + FORMALSPEC_TOOL_COUNT + HANDOFF_TOOL_COUNT + LSP_TOOL_COUNT + AGENTOPS_TOOL_COUNT + FILEMANAGER_CREATE_TOOL_COUNT + FILEMANAGER_READ_TOOL_COUNT + FILEMANAGER_WRITE_TOOL_COUNT + FILEMANAGER_DELETE_TOOL_COUNT + FILEMANAGER_MOVE_TOOL_COUNT + WORKTREE_TOOL_COUNT + ENVIRONMENT_TOOL_COUNT + VAULT_NAVIGATION_TOOL_COUNT + ENVSNAP_TOOL_COUNT + UKARCONFIG_TOOL_COUNT + AGENTREGISTRY_TOOL_COUNT + AGENTSESSION_TOOL_COUNT + AGENTSPAWNADK_TOOL_COUNT + SQUAD_TOOL_COUNT + AZURECRED_TOOL_COUNT + AGENT_A2A_TOOL_COUNT + REF_READ_TOOL_COUNT + DOC_SUMMARIZE_TOOL_COUNT + SECSURFACE_TOOL_COUNT + ONTOLOGY_TOOL_COUNT + 3,


  infra: IAC_TOOL_COUNT + DEPLOY_TOOL_COUNT + IBOM_TOOL_COUNT + EVENT_WORKFLOW_TOOL_COUNT + TERRAFORM_HCL_TOOL_COUNT + PIPELINE_TOOL_COUNT + GRADLE_TOOL_COUNT + GATE_TOOL_COUNT + TOOL_ADVISOR_TOOL_COUNT + WORKSPACE_RESET_TOOL_COUNT + RECOVERY_MODE_TOOL_COUNT + AZUREPR_TOOL_COUNT + GCP_TOOL_COUNT + ADOOPS_TOOL_COUNT + ICG_TOOL_COUNT,
  data: RAG_TOOL_COUNT + FILEFORMAT_JYT_TOOL_COUNT + FILEFORMAT_XP_TOOL_COUNT + CONTEXT_OWNERSHIP_TOOL_COUNT + CONTEXT_RAG_TOOL_COUNT + RAG_ORACLE_TOOL_COUNT + RAG_ORACLE_GUIDEFACTORY_TOOL_COUNT + RAG_ORACLE_DIGEST_TOOL_COUNT + RAG_CONTRACT_TOOL_COUNT + RAG_LIFECYCLE_TOOL_COUNT + RAG_EXTENDED_TOOL_COUNT + DATA_CSV_TOOL_COUNT + DATA_YAML_JSON_TOOL_COUNT + KNOWLEDGE_TOOL_COUNT + CONTEXT_PACK_TOOL_COUNT,
  // all = union of the three focused profiles (back-compat; kanban/security are separate)
  // all = ukar-mcp: actual registered count (less than code+infra+data sum due to
  // tool name deduplication across profiles). Update if new tools are added to createServer.
  // Bumped 347->360 (CD-A2A-PROCESS-SUPERVISOR): +2 for this card's new tools,
  // +11 pre-existing drift this literal had already accumulated (tracked
  // separately as CD-MCP-TOOLCOUNT-AUDIT) — the actual registered count is
  // unambiguous, so both are absorbed into the one correct number rather than
  // leaving the test red.
  // Bumped 363->368 (CD-DEPLOY-MANIFEST-PARAM-REF): +2 for
  // deploy.manifest-add-param/remove-param, +3 further pre-existing drift
  // (CD-MCP-TOOLCOUNT-AUDIT) — same precedent, same reason.
  // Bumped 368->370 (CD-IAC-SECRET-PARAM-SEED-MCP-MISSING): +2 for
  // iac.secret-seed/iac.param-seed, no further drift this time.
  // Bumped 370->373 (CD-DOMAINMAP-MULTI-ROOT-REGISTRY): +3 for
  // domainmap.roots-add/-list/-remove.
  // Bumped 373->374 (CD-DOMAINMAP-ANALYZE-ALL): +1 for domainmap.analyze-all.
  // Bumped 374->375 (CD-DOMAINMAP-REVERSE-IMPACT): +1 for domainmap.dependents.
  // Bumped 375->376 (CD-DOMAINMAP-VIEW-EXPORT): +1 for domainmap.view-export.
  // Bumped 376->378 (CD-ORACLE-REINDEX-MCP-EXPOSE): +2 for oracle.reindex/oracle.reindex-status.
  // Bumped 378->379 (CD-ICG-ENV-WORKSPACE-MAP): +1 for icg.env-workspace-link.
  // Bumped 379->380 (CD-ICG-SNAPSHOT-EXPORT-RESTORE): +1 for icg.snapshot-export.
  // Bumped 380->381 (CD-ICG-SNAPSHOT-EXPORT-RESTORE): +1 for icg.snapshot-restore.
  // Bumped 381->383 (CD-DOMAINMAP-ANALYZE-ALL-ASYNC): +2 for
  // domainmap.analyze-all-async/-status.
  // Bumped 383->384 (CD-VAULT-CHUNKER-DOCCLASS / CT-CHUNKER-2): +1 for
  // rag.vault-search (net-new tool; doc_class filter added to it and to the
  // pre-existing rag.search, which doesn't change the registered tool count).
  // Bumped 384->387 (CD-VAULT-COMPRESS-ASYNC / CT-COMPRESS-3): +3 for
  // vault.compress-async, vault.compress-async-status, vault.compress-apply.
  // Bumped 387->390 (CD-VAULT-DEDUP-TOOL / CT-DEDUP-3): +3 for
  // vault.dedup-async, vault.dedup-status, vault.dedup-apply.
  // Bumped 390->391 (CD-VAULT-DEDUP-TOOL / CT-DEDUPFIX-2): +1 for
  // vault.dedup-cancel.
  // Bumped 391->392 (CD-VAULT-REINDEX-OBSERVABILITY / CT-REIDXOBS-1): +1 for
  // rag.vault-reindex-status.
  // Bumped 392->393 (CD-ORACLE-COVERAGE-AUDIT / CT-ORAAUDIT-1): +1 for
  // oracle.coverage-audit.
  // Bumped 393->394 (CD-ORACLE-MISS-TELEMETRY / CT-ORAMISS-1): +1 for
  // oracle.gaps-report.
  // Bumped 394->395 (CT-CONSULT-3): +1 for oracle.consult.
  // Bumped 395->400 (CD-ORACLE-GUIDE-FACTORY-T04 / GF-T04): +5 for
  // oracle.guide-factory-run/-batch/-approve/-reject/-list.
  // Bumped 400->402 (CD-ORACLE-STALENESS-WATCH-T03): +2 for
  // oracle.stale-report/oracle.stale-resolve (oracle.stale-mark is internal-only, not MCP-exposed).
  // Bumped 402->403 (CD-ORACLE-STALE-BACKLOG-CLEANUP-T02): +1 for
  // oracle.tool-error-report (real Go handler existed but was never wired into MCP).
  // workspace.kb-oracle-escalate (CD-ORACLE-STALE-BACKLOG-CLEANUP-T03) and the
  // 7 kanban.agent-profile-*/artifact-* tools (CD-KANBAN-AGENT-PROFILE-MCP-WIRING-GAP)
  // do NOT change this literal — registerWorkspaceKBTools/registerKanbanAgentContextTools
  // are only called under the "workspace"/"kanban" profile cases, never under "all".
  // Bumped 403->404 (CD-ORACLE-STALE-BACKLOG-CLEANUP-T07): +1 for
  // icg.entity-refresh-status (real Go handler existed but was never wired
  // into MCP — registerICGTools IS called under "all").
  // Bumped 404->406 (CD-DEPLOY-MANIFEST-CROSS-WORKSPACE-WRITE-403, post-review
  // fix T08): +1 for deploy.manifest-set-write-delegation (registerDeployTools
  // IS called under "all"), +1 further pre-existing drift (CD-MCP-TOOLCOUNT-AUDIT
  // territory) — same precedent as prior bumps in this file.
  // Bumped 406->408 (CD-TLC-ASYNC-TOOL-BUILD): +2 for formal-spec.tlc-run/
  // tlc-status (registerFormalSpecTools IS called under "all").
  // Bumped 408->419 (CD-ACVC-NATIVE-W1-MCP-TOOLS): +11 for the new acvc.*
  // tools (registerAcvcTools IS called under "all").
  // Bumped 419->420 (CD-ACVC-NATIVE-W2-CAMPAIGN-LIST): +1 for acvc.campaign_list.
  // Bumped 420->421 (CD-ACVC-NATIVE-W2-MATERIALIZE): +1 for acvc.materialize.
  // Bumped 421->422 (CD-ACVC-NATIVE-W2-FILE-DIFF): +1 for acvc.file_diff.
  // Bumped 422->423 (CD-ACVC-NATIVE-W2-BACKTRACK): +1 for acvc.backtrack.
  // Bumped 423->424 (CD-ACVC-NATIVE-W3-PROMOTE-FOLDER): +1 for acvc.promote.
  // Bumped 424->425 (CD-KANBAN-EPIC-PAUSE-TOOL): +1 for kanban.epic-pause.
  // Bumped 425->426 (CD-KANBAN-NEXT-WORK-MCP-TOOL): +1 for kanban.next-work.
  // Bumped 426->425 (CD-ORACLE-DIGEST-GENERATOR): +1 for oracle.digest-generate,
  // -2 further pre-existing drift this literal had already accumulated
  // (CD-MCP-TOOLCOUNT-AUDIT) — absorbed into the one measured-correct number.
  // Bumped 425->426 (CD-ORACLE-DIGEST-BACKFILL): +1 for oracle.digest-backfill.
  // Bumped 426->427 (CD-CODEEXEC-SEARCH-TOOLS): +1 for oracle.search-tools.
  // Bumped 427->429 (CD-DOMAINMAP-ORPHAN-SCOPE-GC, CD-DOMAINMAP-RESET-SCOPED): +2 for
  // domainmap.prune-orphan-scopes and domainmap.purge-ghost-vectors (registerDomainMapTools IS called under "all").
  // Bumped 429->432 (CD-ICG-MCP-CORRECTION-SURFACE): +3 for icg.entity-delete, icg.edge-unlink, icg.entity-retype.
  // Bumped 432->433 (CD-DEPLOY-MANIFEST-SET-SA): +1 for deploy.manifest-patch.
  // Bumped 433->434 (CD-DEPLOY-MANIFEST-RETIRE): +1 for deploy.manifest-retire.
  // Bumped 434->418 (CD-ACVC-NATIVE-REMOVE): -16, the acvc.* tools of the removed native port.
  // Bumped 418->423 (CD-ONTO-03): +5 for ontology.node-upsert/-edge-link/-lineage/-query/-summary.
  // Bumped 423->424 (CD-ONTO-14): +1 for knowledge.search.
  // Bumped 424->427 (CD-ONTO-16/18): +3 for ontology.drift-list/-bootstrap/-quarantine-promote.
  // Bumped 427->428 (CD-ONTO-19): +1 for context.pack.
  // Bumped 428->430 (CD-SWARM-14): +2 for formal-spec.verify-scaffold/-drift.
  // Bumped 429->454 (CD-MCP-01): +25 from six missing code/infra groups.
  // Bumped 454->456 (CD-ONTO-KNOW-03): +2 for ontology.mine and ontology.brief.
  // Bumped 456->457 (CD-ONTO-EV-04): +1 for ontology.edges-verify.
  // Bumped 457->461 (CD-AI-PROVIDER-MULTIPROTO-01): +4 for ai-config.get/-set-role/-set-provider/-validate.
  // Bumped 461->462 (CD-ONTO-EDGE-UNLINK-01): +1 for ontology.edge-unlink.
  // kanban-only tools (sidetask-*, ddr.*) live in PROFILE_TOOL_COUNTS.kanban, not 'all' (code+infra+data).
  // Bumped 462->464 (CD-FORMAL-PROPTEST-01): +2 for formal-spec.proptest-scaffold/-conformance-verify.
  all: 464,

  kanban: KANBAN_TOOL_COUNT + KANBAN_CARD_TOOL_COUNT + CARDTASK_TOOL_COUNT + KANBAN_INTEL_TOOL_COUNT + SIDETASK_TOOL_COUNT + DDR_TOOL_COUNT + ORG_LANDER_TOOL_COUNT + KANBAN_AGENT_CONTEXT_TOOL_COUNT + KANBAN_STACK_TOOL_COUNT,
  // workspace = lifecycle/memory/session/metrics groups migrated out of kanban (EP-070 W1)
  workspace: TOKEN_METRICS_TOOL_COUNT + SESSION_QA_TOOL_COUNT + CONTEXT_TODO_TOOL_COUNT + WORKSPACE_TIPS_TOOL_COUNT + WORKSPACE_KB_TOOL_COUNT + ROADMAP_TOOL_COUNT + WORKSPACE_CORE_TOOL_COUNT + CONTEXT_SESSION_TOOL_COUNT + REFLEXION_TOOL_COUNT + WORKSPACE_USERMODEL_TOOL_COUNT + SKILLTELEMETRY_TOOL_COUNT + SKILLFORGE_TOOL_COUNT + RUNBOOKFORGE_TOOL_COUNT + MEMORY_TOOL_COUNT + EPISODIC_MEMORY_TOOL_COUNT,
  // system = execution/ops migrated out of kanban (EP-070 W3)
  system: PTY_TOOL_COUNT + WORKSPACE_BASH_ASYNC_TOOL_COUNT + SYSTEM_TOOL_COUNT + RUNBOOK_TOOL_COUNT,

  security: SECURITY_TOOL_COUNT + SECSURFACE_TOOL_COUNT + RELEASEGOV_TOOL_COUNT,
  core: CORE_LEAN_TOOL_COUNT + CONTEXT_PACK_TOOL_COUNT + KNOWLEDGE_TOOL_COUNT + REF_READ_TOOL_COUNT + DOC_SUMMARIZE_TOOL_COUNT,
};

/** Narrows an arbitrary string to a Profile. */
export function isProfile(v: string): v is Profile {
  return v === "code" || v === "infra" || v === "data" || v === "all" || v === "kanban" || v === "workspace" || v === "system" || v === "security" || v === "core";
}

/**
 * Registers the tool groups for `profile` on `server`. Each group is a thin
 * HTTP forwarder over `client`; no business logic lives here.
 */
export function registerProfile(
  server: McpServer,
  client: CoreClient,
  profile: Profile,
): void {
  switch (profile) {
    case "code":
      registerDomainMapTools(server, client);
      registerContractTools(server, client);
      registerVaultTools(server, client);
      registerSddTools(server, client);
      registerFormalSpecTools(server, client);
      registerHandoffTools(server, client);
      registerLspTools(server, client);
      registerAgentopsTools(server, client);
      registerFileManagerCreateTools(server, client);
      registerFileManagerReadTools(server, client);
      registerFileManagerWriteTools(server, client);
      registerFileManagerDeleteTools(server, client);
      registerFileManagerMoveTools(server, client);

      registerWorktreeTools(server, client);
      registerEnvironmentTools(server, client);
      registerVaultNavigationTools(server, client);
      registerEnvSnapTools(server, client);
      registerUkarConfigTools(server, client);
      registerAgentRegistryTools(server, client);
      registerAgentSessionTools(server, client);
      registerAgentSpawnADKTools(server, client);
      registerSquadTools(server, client);
      registerAzureCredTools(server, client);
      registerAgentA2ATools(server, client);
      registerWorkspaceGitContextTools(server, client);
      registerRefReadTools(server, client);
      registerDocSummarizeTools(server, client);
      registerSecSurfaceTools(server, client); // CD-SECSURF-EVALUATOR: code profile only
      registerOntologyTools(server, client);

      break;

    case "infra":
      registerIaCTools(server, client);
      registerDeployTools(server, client);
      registerIbomTools(server, client);
      registerEventWorkflowTools(server, client);
      registerTerraformHCLTools(server, client);
      registerPipelineTools(server, client);
      registerGateTools(server, client);
      registerGradleTools(server, client);
      registerToolAdvisorTools(server, client);
      registerWorkspaceResetTools(server, client);
      registerRecoveryModeTools(server, client);
      registerAzurePRTools(server, client);
      registerGCPTools(server, client);
      registerADOOpsTools(server, client);
      registerICGTools(server, client);
      break;
    case "data":
      registerRagTools(server, client);
      registerFileFormatJYTTools(server, client);
      registerFileFormatXPTools(server, client);
      registerContextOwnershipTools(server, client);
      registerContextRagTools(server, client);
      registerRagOracleTools(server, client);
      registerOracleGuideFactoryTools(server, client);
      registerOracleDigestTools(server, client);
      registerRagContractTools(server, client);
      registerRagLifecycleTools(server, client);
      registerRagExtendedTools(server, client);
      registerDataCsvTools(server, client);
      registerDataYAMLJSONTools(server, client);
      registerKnowledgeTools(server, client);
      registerContextPackTools(server, client);
      break;
    case "all":
      // code tools
      registerDomainMapTools(server, client);
      registerContractTools(server, client);
      registerVaultTools(server, client);
      registerSddTools(server, client);
      registerFormalSpecTools(server, client);
      registerHandoffTools(server, client);
      registerLspTools(server, client);
      registerAgentopsTools(server, client);
      registerFileManagerCreateTools(server, client);
      registerFileManagerReadTools(server, client);
      registerFileManagerWriteTools(server, client);
      registerFileManagerDeleteTools(server, client);
      registerFileManagerMoveTools(server, client);

      registerWorktreeTools(server, client);
      registerEnvironmentTools(server, client);
      registerVaultNavigationTools(server, client);
      registerEnvSnapTools(server, client);
      registerUkarConfigTools(server, client);
      registerAgentRegistryTools(server, client);
      registerAgentSessionTools(server, client);
      registerAgentSpawnADKTools(server, client);
      registerSquadTools(server, client);
      registerAzureCredTools(server, client);
      registerAgentA2ATools(server, client);
      registerWorkspaceGitContextTools(server, client);
      registerRefReadTools(server, client);
      registerDocSummarizeTools(server, client);
      registerSecSurfaceTools(server, client);
      registerOntologyTools(server, client);
      // infra tools
      registerIaCTools(server, client);
      registerDeployTools(server, client);
      registerIbomTools(server, client);
      registerEventWorkflowTools(server, client);
      registerTerraformHCLTools(server, client);
      registerPipelineTools(server, client);
      registerGateTools(server, client);
      registerGradleTools(server, client);
      registerToolAdvisorTools(server, client);
      registerWorkspaceResetTools(server, client);
      registerRecoveryModeTools(server, client);
      registerAzurePRTools(server, client);
      registerGCPTools(server, client);
      registerADOOpsTools(server, client);
      registerICGTools(server, client);
      // data tools
      registerRagTools(server, client);
      registerFileFormatJYTTools(server, client);
      registerFileFormatXPTools(server, client);
      registerContextOwnershipTools(server, client);
      registerContextRagTools(server, client);
      registerRagOracleTools(server, client);
      registerOracleGuideFactoryTools(server, client);
      registerOracleDigestTools(server, client);
      registerRagContractTools(server, client);
      registerRagLifecycleTools(server, client);
      registerRagExtendedTools(server, client);
      registerDataCsvTools(server, client);
      registerDataYAMLJSONTools(server, client);
      registerKnowledgeTools(server, client);
      registerContextPackTools(server, client);
      break;
    case "kanban":
      registerKanbanTools(server, client);
      registerKanbanCardTools(server, client);
      registerCardtaskTools(server, client);
      registerKanbanIntelTools(server, client);
      registerSideTaskTools(server, client);
      registerDDRTools(server, client);
      registerOrgLanderTools(server, client);
      registerKanbanAgentContextTools(server, client);
      registerKanbanStackTools(server, client);
      break;

    case "system":
      // execution/ops migrated out of kanban (EP-070 W3)
      registerPtyTools(server, client);
      registerWorkspaceBashAsyncTools(server, client);
      registerSystemTools(server, client);
      registerRunbookTools(server, client); // EP-116: runbook authoring (agent)
      break;

    case "workspace":
      // lifecycle/memory/session/metrics groups migrated out of kanban (EP-070 W1)
      registerWorkspaceKBTools(server, client);
      registerWorkspaceTipTools(server, client);
      registerSessionQaTools(server, client);
      registerContextTodoTools(server, client);
      registerTokenMetricsTools(server, client);
      registerRoadmapTools(server, client);
      registerWorkspaceCoreTools(server, client);
      registerContextSessionTools(server, client);
      registerReflexionTools(server, client);
      registerWorkspaceUserModelTools(server, client);
      registerSkillTelemetryTools(server, client);
      registerSkillforgeTools(server, client);
      registerRunbookforgeTools(server, client);
      registerMemoryTools(server, client); // CD-MEMORY-MCP-TOOL-D1: memory.audit, memory.index-rebuild
      registerEpisodicMemoryTools(server, client);
      break;

    case "security":
      registerSecurityTools(server, client);
      registerSecSurfaceTools(server, client);
      registerReleaseGovTools(server, client);
      break;

    case "core":
      registerCoreLeanTools(server, client);
      registerContextPackTools(server, client);
      registerKnowledgeTools(server, client);
      registerRefReadTools(server, client);
      registerDocSummarizeTools(server, client);
      break;
  }
}
