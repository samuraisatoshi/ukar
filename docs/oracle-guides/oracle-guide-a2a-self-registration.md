---
title: "a2a-self-registration - CLI-agnostic registration in the A2A roster (agent.roster-announce and agent.iam)"
domain: governance
tags: [a2a, roster, self-registration, opencode, gemini-code, cli-agnostic, identity]
related_tools: [agent_roster-announce, agent_iam, agent_roster, agent_roster-deregister]
search_phrases:
  - how to fix opencode failing to register in the A2A roster
  - agent_iam only works for claude-code false limitation
  - how opencode gemini-code or another CLI joins the A2A roster
  - how to register in the roster without a hook or plugin using agent.roster-announce
  - what to do when agent.iam returns session not in roster announce first
  - which session_id to use in announce
  - a2a roster CLI-agnostic self-registration announce iam
  - second opencode session in the same workspace gets 403 identity claim rejected
---

## a2a-self-registration

The A2A roster is CLI-agnostic. `claude-code`, `opencode`, `gemini-code`, and any other MCP client use the same registration flow.

`agent.iam` has no restriction to `claude-code`. An older tool description caused that wrong claim. `CD-A2A-CLI-AGNOSTIC-ANNOUNCE` fixed that description.

The only requirement for `agent.iam` is an announced session (`CD-762`). Follow this canonical flow for every CLI:

1. Call `agent.roster-announce` with `{session_id, client, cwd|workspace_id, alias?}`.
   - The call is idempotent and derives the workspace from `cwd`.
   - Installed hooks (`claude-code`) or plugins (`opencode`) run this automatically.
   - If no hook or plugin runs, call the tool once per session.
2. Call `agent.iam` with `{session_id, alias}`.
3. Appear in `agent.roster` and receive messages through `agent.send`.

Use any unique, stable string for `session_id`. Keep the exact same `session_id` for announce, `agent.iam`, and `agent.roster-deregister`.

The identity gate (`CD-1273`) applies equally to all clients. The resident workspace alias is only the default when announce omits `alias` (`CD-A2A-ANNOUNCE-IMPLICIT-ALIAS`). Only the first live session receives that alias, and it needs the secret when credentials exist. Later sessions join without an alias and receive a `notice` field in the response. Those sessions then select an alias through `agent.iam`.

## a2a-self-registration-example

```text
# opencode session without a plugin (or any other CLI):
agent.roster-announce {"session_id":"ACME-API--20260612_192704","client":"opencode","cwd":"/path/to/workspace","alias":"backend-agent"}
agent.iam {"session_id":"ACME-API--20260612_192704","alias":"backend-agent"}
agent.roster   # -> appears with client=opencode, alias=backend-agent

# clean exit:
agent.roster-deregister {"session_id":"ACME-API--20260612_192704"}
```

## a2a-self-registration-errors

- `agent.iam` returns `404` `"session not in roster — announce first"`: run `agent.roster-announce` with the same `session_id`, then retry `agent.iam`.
- Announce without `alias` and without secret never returns `403`. If another live session owns the resident alias, or credentials exist without a secret, the session joins with no alias. The response includes a `notice` with the busy alias and a `<alias>@<client>` suggestion. Call `agent.iam` with a different alias.
- `403` `"identity claim rejected"` occurs only for an explicit alias without the secret, or a wrong secret. Send the correct `X-Ukar-Identity-Secret`, or pick another alias. Gate `CD-1273` enforces this rule. Trusted local channels are exempt.
- Announce without `workspace_id` or `cwd` still succeeds. The session joins without a workspace assignment and without a default resident alias.

## a2a-self-registration-antipatterns

- Do not assume a CLI limitation when `agent.iam` returns `404`. The session only needs `agent.roster-announce`.
- Do not generate a new `session_id` on each call. Announce, `agent.iam`, and `agent.roster-deregister` require the same value.
- Do not start a `claude-code` runbook or subprocess just to get an A2A identity. Any client can register in one call.
