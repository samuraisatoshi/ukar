---
title: "rbac-policy — audit, read, update, and validate RBAC policies in Ukar"
domain: tools
tags: [rbac, policy, security, audit, validate, ukar-security]
related_tools: [rbac_policy-audit, rbac_policy-show, rbac_policy-update, rbac_policy-validate]
search_phrases:
  - how to audit RBAC policies for a workspace or service in Ukar
  - how to read the current access policy of an agent or resource
  - how to update access permissions in Ukar with RBAC
  - how to validate an RBAC policy before applying it
  - which permissions an agent has in the current workspace
  - how to check if an access policy is correct in Ukar
---

## rbac-policy

These tools manage Role-Based Access Control (RBAC) policies in Ukar. RBAC controls which agents, sessions, and tools access each resource and operation in a workspace. `rbac_policy-audit` runs a full audit of active policies. It returns findings by severity (`high`, `medium`, `low`), such as excess permissions, unused roles, and least-privilege violations. `rbac_policy-show` returns the access policy for one subject (agent, session, or service account), including roles and effective permissions. `rbac_policy-update` replaces the full policy for one subject, not a merge. `rbac_policy-validate` checks syntax, known roles, and conflicts without saving the policy.

## rbac-policy-parameters

`rbac_policy-audit` requires `workspaceId`. It accepts optional `severity` (`high|medium|low|all`, default `all`) to filter findings. `rbac_policy-show` requires `workspaceId` and `subject` (agent name, session ID, or service account email). It accepts optional `format` (`summary|full`, default `summary`). `rbac_policy-update` requires `workspaceId`, `subject`, and the full `policy` object (`roles: []`, `permissions: []`, `deny: []`). It accepts optional boolean `dry_run`, which validates without saving. `rbac_policy-validate` requires `workspaceId` and `policy`.

## rbac-policy-example

```text
# Audit workspace policies
rbac_policy-audit workspaceId="UKAR" severity="high"
# Returns: {findings: [{severity:"high", subject:"agent:legacy-bot", issue:"has roles/admin — violates least-privilege", recommendation:"reduce to roles/card-executor"}]}

# Show an agent policy
rbac_policy-show workspaceId="UKAR" subject="agent:claude" format="full"
# Returns: {subject:"agent:claude", roles:["roles/card-executor","roles/oracle-reader"], permissions:[...], deny:[]}

# Validate a new policy before applying it
rbac_policy-validate workspaceId="UKAR" policy={"roles":["roles/card-executor"],"permissions":["kanban.*"],"deny":["kanban.card-delete"]}
# Returns: {valid: true, warnings: ["role roles/card-executor already grants kanban.* — explicit permission is redundant"]}

# Test the update with dry_run first
rbac_policy-update workspaceId="UKAR" subject="agent:claude" policy={"roles":["roles/card-executor","roles/oracle-reader"],"permissions":[],"deny":[]} dry_run=true

# Apply the final policy
rbac_policy-update workspaceId="UKAR" subject="agent:claude" policy={"roles":["roles/card-executor","roles/oracle-reader"],"permissions":[],"deny":[]}
```

## rbac-policy-errors

`rbac_policy-show` with a missing `subject` returns 404. `rbac_policy-update` with an unknown role returns 422 with `unknown role: roles/xyz`. `rbac_policy-update` with an empty or incomplete `policy` returns 400. `rbac_policy-validate` returns `{valid: true, warnings: ["deny rule overrides role permission"]}` when a `deny` rule overrides a role permission. That conflict is valid and intentional. `rbac_policy-audit` without policy read permission returns 403. `rbac_policy-update` on a missing `subject` returns 404 with `subject not found`.

## rbac-policy-antipatterns

Do not send a partial policy to `rbac_policy-update`. It replaces the full policy and removes omitted roles. Always run `rbac_policy-validate` and `dry_run=true` before you update production policies. A bad policy blocks agents immediately. Do not ignore `severity=high` findings from `rbac_policy-audit`. Broad permissions raise prompt injection risk. Do not assign `roles/admin` to automation agents. Define granular roles that follow least privilege.
