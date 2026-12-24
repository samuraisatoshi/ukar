---
title: "pty-session - manage interactive PTY sessions in Ukar"
domain: tools
tags: [pty, session, terminal, interactive, shell, ukar-system]
related_tools: [pty_session-start, pty_session-close, pty_session-list, pty_session-read, pty_session-write]
search_phrases:
  - how to open an interactive terminal session in Ukar
  - how to send commands to an interactive process in Ukar
  - how to read output from a PTY session in Ukar
  - how to close a PTY session in Ukar
  - how to list active PTY sessions in Ukar
  - when to use pty_session vs system_bash in Ukar
---

## pty-session

The `pty_session-*` tools manage interactive PTY (pseudo-terminal) sessions in `ukar-system`. Use them when a process requires a real TTY, such as interactive editors, REPLs, or tools checking `isatty`.

Unlike fire-and-forget `system_bash`, a PTY keeps the process alive between writes for sequential interaction.

- `pty_session-start workspaceId="W" command="<cmd>"` starts a PTY session and returns a `session_id`.
- `pty_session-write workspaceId="W" session_id="<sid>" input="<text>"` sends text to the session stdin.
- `pty_session-read workspaceId="W" session_id="<sid>"` reads accumulated stdout and stderr from the TTY.
- `pty_session-list workspaceId="W"` lists active PTY sessions and their states.
- `pty_session-close workspaceId="W" session_id="<sid>"` stops the session and releases the process.

## pty-session-parameters

- `pty_session-start`: `workspaceId` and `command` are mandatory. `env` is optional for extra environment variables. `cols` and `rows` are optional (default `80x24`).
- `pty_session-write`: `workspaceId`, `session_id`, and `input` are mandatory. Include `"\n"` or `"\r"` in `input` to simulate Enter.
- `pty_session-read`: `workspaceId` and `session_id` are mandatory. `offset` is optional (byte offset for incremental reads without duplicate output).
- `pty_session-list`: `workspaceId` is mandatory.
- `pty_session-close`: `workspaceId` and `session_id` are mandatory. `signal` is optional (default `SIGTERM`; pass `SIGKILL` to force exit).

## pty-session-example

```text
# start an interactive Python REPL session
pty_session-start workspaceId="UKAR" command="python3"
# returns: {session_id: "pty-abc123", pid: 45678, status: "running"}

# send code to the REPL
pty_session-write workspaceId="UKAR" session_id="pty-abc123" input="import json\n"
pty_session-write workspaceId="UKAR" session_id="pty-abc123" input="print(json.dumps({'status': 'ok'}))\n"

# read accumulated output
pty_session-read workspaceId="UKAR" session_id="pty-abc123"
# returns: {output: "Python 3.11.0\n>>> import json\n>>> print(...)\n{\"status\": \"ok\"}\n>>> ", offset: 87}

# incremental read from the previous offset
pty_session-read workspaceId="UKAR" session_id="pty-abc123" offset=87

# list active sessions
pty_session-list workspaceId="UKAR"
# returns: [{session_id:"pty-abc123", command:"python3", pid:45678, status:"running", created_at:"..."}]

# close the session
pty_session-close workspaceId="UKAR" session_id="pty-abc123"
```

## pty-session-errors

- `pty_session-write` on a missing or closed session: returns `404` `"session not found"`.
- `pty_session-start` with a `command` missing from `PATH`: returns `422` `"command not found"`.
- `pty_session-read` on an exited session: returns final output with `status: "exited"` and `exit_code`.
- `pty_session-close` on an already closed session: returns `404`.
- Interactive password prompts (such as `sudo`): send the password with `"\n"`, and watch for terminal echo.

## pty-session-antipatterns

- Do not use PTY for non-interactive commands. Use `system_bash` for scripts that do not need a TTY.
- Do not leave sessions open. Call `pty_session-close` when finished. Open PTY processes keep consuming resources until timeout or close.
- Do not call `pty_session-read` without `offset` in polling loops. Always pass the previous `offset` for incremental reads.
- Watch for echoed input. The TTY can echo your input into `pty_session-read` output. Separate input from output using `offset` or the detected prompt.
