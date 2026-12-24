---
description: Generates a production health page specification from the latest WorkspaceHealthReport
---
Generate a production health page specification from the latest `WorkspaceHealthReport`:

1. Find the most recent workspace health report in `09-Dashboards/` matching `workspace-health-*.md`.
2. If no report exists, run `/workspace-health` first to generate one.
3. Call `workspace-info` to get the workspace name and detected stack.
4. Call `workspace-health-specs` with the report data, workspace name, and stack.
5. Save the spec document to `architecture/` with `vault-create-document`. Set `doc_class` to `architecture` because this is an infra specification, not a card scope doc.
6. Report the spec filename and key endpoints to the user.

The spec document includes:
- API contracts: `/health`, `/metrics` (Prometheus), `/health/zabbix`, and `/health/stream` (SSE).
- Component tree in Mermaid.
- TypeScript interfaces for the data model.
- Recommended stack based on the workspace.
- Monitoring integration guide (Grafana, Zabbix).
- Obscure URL pattern for BoC and Infra team access.
