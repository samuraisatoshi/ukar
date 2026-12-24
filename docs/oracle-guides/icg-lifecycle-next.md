title: "icg.lifecycle-next - Wizard decision engine that returns the next infra provisioning step"
namespace: oracle
domain: tools
tags: [icg, lifecycle, wizard, decision, infra, env, intent, drift, provisioning, onboarding, audit]
related_tools: [icg.type-register, icg.type-list, icg.relation-register, icg.relation-list, icg.entity-register, icg.entity-get, icg.entity-update, icg.entity-list, icg.entity-delete, icg.entity-refresh-status, icg.edge-link, icg.graph-view, icg.derive-consumers, icg.gate-check, icg.policy-add, icg.policy-list, icg.policy-deactivate, icg.compliance-eval, icg.compliance-report, icg.diff, icg.assess-schedule, icg.assess-status, icg.gate-list, icg.import-from-state, icg.discover, icg.entity-history, icg.edge-history, icg.resolve-config, icg.env-workspace-link, icg.snapshot-export, icg.snapshot-restore]
search_phrases:
  - "what is the next provisioning wizard step using icg.lifecycle-next"
  - "how to get the next infrastructure step with icg.lifecycle-next"
  - "example call for icg.lifecycle-next with intent and drift"
  - "icg.lifecycle-next parameters and responses"

## icg-lifecycle-next
The `POST /tools/icg.lifecycle-next` endpoint returns the next step in the declare-first infrastructure workflow.
It reads the current ICG graph state (entities, edges, and gate) for an environment.
You can also pass optional intent and drift counts.
The response includes the next action, tool arguments, blockers, checklist, and `guide_ref`.
Call this tool in a loop.
Run the returned step, refresh drift counts with `icg.test-drift`, and call the tool again.
Use this endpoint as the entry point for provisioning, onboarding, and audits.
Do not start with direct calls to `gcp-*` or `terraform-*` tools.

## icg-lifecycle-next-parameters
| Name | Type | Required | Note if omitted |
|------|------|----------|-----------------|
| `env` | string | Yes | Server rejects the request without `env`. |
| `intent` | enum `["provision","onboard","audit"]` | Optional | The engine selects intent from the current graph state. |
| `drift_missing_in_gcp` | int | Optional | Omission means no known resources missing in GCP. |
| `drift_undeclared_in_graph` | int | Optional | Omission means no known resources missing from the graph. |

## icg-lifecycle-next-example
### Request

```json
POST /tools/icg.lifecycle-next HTTP/1.1
Content-Type: application/json

{
  "env": "prod",
  "intent": "provision",
  "drift_missing_in_gcp": 2,
  "drift_undeclared_in_graph": 0
}
```

### Expected response (example structure)

```json
{
  "step": "create-network",
  "intent": "provision",
  "description": "Create the VPC network required for the application.",
  "tool": "gcp.network-create",
  "args": {
    "name": "app-vpc",
    "region": "us-central1"
  },
  "blocked": false,
  "blockers": [],
  "checklist": ["Validate CIDR block", "Ensure no overlapping networks"],
  "guide_ref": "https://docs.example.com/guides/network-setup",
  "done": false
}
```

## icg-lifecycle-next-errors
The provided code defines no custom error codes for this endpoint.
The HTTP handler returns `400 Bad Request` for missing or invalid fields such as `env`.
Unexpected decision logic failures return `500 Internal Server Error`.

## icg-lifecycle-next-antipatterns
- **Do not omit `env`.** This parameter is mandatory. Omission returns `400`.
- **Do not pass an invalid `intent`.** Allowed values are `"provision"`, `"onboard"`, and `"audit"`. Other values return `400`.
- **Do not pass negative or non-integer drift counts.** Fields `drift_missing_in_gcp` and `drift_undeclared_in_graph` require valid integers.
- **Do not expect this endpoint to run provisioning actions.** It returns only the next step. Run the returned `tool` with `args` yourself.
- **Do not call this endpoint only once.** The workflow is incremental. Repeat the loop until `done` is `true`.
