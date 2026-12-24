# IaC & Deploy (EP-003)

The **iac** and **deploy** bounded contexts port legacy UKAR IaC and deployment tools into `ukar-core`. Both use pure Go with DDD layers. HTTP exposes these tools at `POST /tools/iac.*` and `POST /tools/deploy.*`. The thin `ukar-mcp` layer forwards them to AI coding clients.

> Ukar never emits secrets. It masks config keys and env vars marked `secret` as `***` in all API responses, logs, and diagrams. It reads cloud credentials and the Azure DevOps PAT only from the environment and never logs them.

## Architecture

Both contexts follow inward-pointing layers (`domain → app → infra`). The composition root wires them together.

::: mermaid
graph TD
    subgraph domain["internal/domain"]
        IAC["iac<br/>ConfigKey · IaCDomain · Drift<br/>DomainStatus FSM · Inspector port"]
        DEP["deploy<br/>Manifest · Pipeline · Gate<br/>pipeline FSM · Reconciler port"]
    end
    subgraph app["internal/app"]
        IACS["iacapp<br/>Config · Domain · Drift · Apply · Viz"]
        DEPS["depapp<br/>Manifest · Pipeline · Gate · Reconcile · Generation · Viz"]
    end
    subgraph infra["internal/infra"]
        TF["terraform.TerraformInspector<br/>(implements iac.Inspector)"]
        CL["cloud.CloudReconciler<br/>(implements deploy.Reconciler)"]
        ADO["azuredevops.AzureDevOpsSync<br/>REST · PAT from env"]
        PG["postgres Pg* repos"]
        HTTP["httpapi<br/>/tools/iac.* · /tools/deploy.*"]
    end
    IACS --> IAC
    DEPS --> DEP
    TF -.implements.-> IAC
    CL -.implements.-> DEP
    PG -.implements.-> IAC
    PG -.implements.-> DEP
    HTTP --> IACS
    HTTP --> DEPS
:::

External adapters fail fast at call time. If the `terraform` binary, cloud binary, or a required credential is absent, the adapter returns `ErrInspectorUnavailable` or `ErrReconcilerUnavailable`. The server still starts and serves all other tools.

## Pipeline state machine

`deploy` pipelines move through a pure FSM (`pipeline_fsm.go`). Promotion stops while any gate returns `Blocks()`.

::: mermaid
graph LR
    pending --> running
    running --> promoted
    running --> failed
    running --> cancelled
    promoted --> rolled_back
    failed --> running
:::

## Diagram tools

The visualization tools output Mermaid diagrams that you can paste into a wiki page.

| Tool | Diagram |
|---|---|
| `iac.viz-topology` | Domain dependency graph |
| `iac.viz-config-graph` | Config keys grouped by environment |
| `iac.viz-parity-matrix` | Cross-environment parity gaps |
| `iac.viz-drift-dashboard` | Latest drift report |
| `deploy.viz-pipeline-topology` | Pipeline stages and history with current state highlighted |
| `deploy.viz-gate-dashboard` | Gates by stage with blocking gates marked |

### Example — IaC topology

::: mermaid
graph TD
    payments_db["payments-db<br/>applied"]
    payments_api["payments-api<br/>planned"]
    payments_db --> payments_api
:::

### Example — deploy gate dashboard

::: mermaid
graph TD
    subgraph preflight
        g0["lint :::passed"]
    end
    subgraph verify
        g1["smoke-test :::blocking"]
    end
:::

## Tool index

- **iac (19):** `config-upsert`, `config-matrix`, `config-parity`, `config-promote`, `config-preflight`, `domain-init`, `domain-list`, `domain-get`, `domain-plan`, `domain-dependency-order`, `drift-detect`, `drift-latest`, `apply`, `mark-drifted`, `fail`, `viz-topology`, `viz-config-graph`, `viz-parity-matrix`, `viz-drift-dashboard`.
- **deploy (33):**
  - Manifests: `manifest-save`, `manifest-get`, `manifest-list`, `manifest-validate`, `manifest-audit`, and 11 manifest mutations.
  - Pipelines: `pipeline-init`, `pipeline-promote`, `pipeline-rollback`, `pipeline-retry`, `pipeline-status`, `pipeline-history`.
  - Gates: `gate-open`, `gate-pass`, `gate-fail`, `gate-skip`, `gate-list`, `gate-blocking`.
  - Automation: `reconcile`, `generate-manifest`, `generate-pipeline`, `viz-pipeline-topology`, `viz-gate-dashboard`.

`ukar-mcp` (`src/tools/iac.ts`, `src/tools/deploy.ts`) forwards all 52 tools.
