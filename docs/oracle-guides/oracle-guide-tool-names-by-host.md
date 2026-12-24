---
title: "tool-names-by-host - MCP tool spelling in Claude Code vs OpenCode (conversion and contract)"
domain: governance
tags: [tool-names, claude-code, opencode, allowed-tools, cardtask-contract, gate-messages]
related_tools: [cardtask_decompose, cardtask_get, cardtask_move, cardtask_dispatch]
search_phrases:
  - how MCP tool names change between Claude Code and OpenCode
  - mcp__ukar-kanban__cardtask_decompose vs ukar-kanban_cardtask_decompose
  - allowed_tools_by_host in the cardtask contract
  - OpenCode agent cannot find tools listed in contract allowed_tools
  - how to convert mcp__server__tool to server_tool
---

## tool-names-by-host

Each Ukar MCP tool has two spellings, one per host client:
- Claude Code writes `mcp__<server>__<tool>` (for example, `mcp__ukar-kanban__cardtask_decompose`).
- OpenCode V2 writes `<server>_<tool>` (for example, `ukar-kanban_cardtask_decompose`).

Server names contain only letters, digits, and hyphens (`ukar-*`).
The first `_` in OpenCode ends the server name. The first `__` after `mcp__` in Claude Code ends the server name.
The rest is the tool name, which can contain `_` and `-`.

To convert between hosts, add or delete the `mcp__` prefix. Change the server-tool separator between `__` and `_`.
Names that match neither format (server with `_`, empty tool, or no separator) produce an error. The core never guesses.

The cardtask contract stores the Claude Code spelling in `allowed_tools`.
Every response with a contract (`decompose`, `create`, `get`, `move`, `update`, `dispatch`) adds `allowed_tools_by_host`. It contains `claude_code`, `opencode`, and `unrecognised`.
The server computes that field per response and never stores it. `cardtask.list` returns a slim projection without a contract.

Hook gate messages print the Claude Code name followed by `(OpenCode: ...)`.
Two implementations enforce this rule: `internal/domain/toolname` (Go) and `scripts/lib/ukar-tool-ref.js` (JS).
Both pass the shared test vectors in `internal/domain/toolname/testdata/vectors.json`.

## tool-names-by-host-example

```text
mcp__ukar-kanban__cardtask_decompose  ->  ukar-kanban_cardtask_decompose
mcp__ukar-code__file_edit-lines       ->  ukar-code_file_edit-lines
cardtask.get -> contract.allowed_tools = ["mcp__ukar-code__file_read"]
                contract.allowed_tools_by_host = {"claude_code":["mcp__ukar-code__file_read"],"opencode":["ukar-code_file_read"]}
gate: mcp__ukar-kanban__cardtask_move (OpenCode: ukar-kanban_cardtask_move) id="CD-XXX-T01" to="doing"
```

## tool-names-by-host-errors

- An OpenCode teammate reads `allowed_tools` and finds no matching host tool. Use `allowed_tools_by_host.opencode` or convert the name.
- A name appears in `allowed_tools_by_host.unrecognised`. It does not match `mcp__<server>__<tool>` (for example, native `Bash` or a server with `_`). The core does not guess. Fix the name or treat it as a native host tool.
- A gate message shows `mcp__...` without `(OpenCode: ...)`. It comes from an old hook. Update the scripts in `scripts/hooks` and restart the session.

## tool-names-by-host-antipatterns

- Do not write only one host spelling in new guides or messages. Write the Claude Code name and include OpenCode with the gate, contract, `toolname`, or `ukar-tool-ref`.
- Do not convert tool names with loose regular expressions. Do not guess server names containing `_`.
- Do not store the OpenCode spelling in `allowed_tools`. Store the Claude Code spelling and derive OpenCode on read.
- Do not detect the host inside the core to pick one spelling. Always return both lists together.
