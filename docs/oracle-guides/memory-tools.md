title: "memory.audit and memory.index-rebuild — audit the memory index and rebuild it"
namespace: oracle
domain: tools
tags: [memory, memory-index, audit, rebuild, retrieval, backup, archive, rollback, claude-code]
related_tools: [memory.audit, memory.index-rebuild, workspace.kb-search, doc.summarize]
search_phrases:
  - "how do I check the size of my memory index"
  - "memory_audit memory_index-rebuild"
  - "rebuild MEMORY.md from the topic files"
  - "my memory index is too big at the start of the session"
  - "does an index line find its memory again"
  - "archive memories that no session reads to make room in the memory index"
  - "ukar-memory-archive runbook plan hash rollback"

## memory-tools
`memory_audit` and `memory_index-rebuild` keep the memory index of the workspace small and correct. The index is the file MEMORY.md of the memory folder, and Claude Code loads it at the start of each session.
The core finds the folder by itself. It is the memory folder that Claude Code keeps for the primary root of the workspace, so the tools take no path.
`memory_audit` only reads. It shows the size of the index now, the lines that miss or break, and the index that a rebuild would write. With `verify`, it also shows how often an index line finds its memory again.
`memory_index-rebuild` is a dry run until you pass `confirm` true. A write keeps a verified backup of the old index first. The new index has plain lines, and each hook is as long as the size limit allows.
Both tools use the local embedding model for the retrieval check.
A SessionStart hook, `memory-index-watch.js`, prints one line when a rebuild is due. A rebuild is due when the index is over 90% of its token budget. It is also due for a line over 120 characters, or for a memory file with no line. The hook only reads files, runs no model and keeps no state, so a rebuild ends the warning.

## memory-tools-parameters
`verify` is a boolean for `memory_audit`. The default is false. With true, the tool embeds the index lines and the openings of the memories with the local model. It measures the retrieval for the index now and for the new index.
`confirm` is a boolean for `memory_index-rebuild`. The default is false, and the call is a dry run. A write needs true.
`min_top3` is a number from 0 to 1. It is the lowest share of memories that their index line must find again. The default is 0.9, and the value 0 means the default.
`max_drop` is a number from 0 to 1. It is the largest fall of that share, compared with the index now. The default is no limit.
The answers are JSON with names and numbers only. They never hold the text of a memory. A list of names holds at most 20 items, and `_total` and `_shown` give the counts.
The block `proposed` has `hook_chars`, `shape` and `runway`. The runway is how many more memories fit before the hooks fall under 40 characters.

## memory-tools-example
The lines below show three calls and the main fields of their answers. The field `mode` is `dry_run`, `applied` or `unchanged`.
```text
{"verify":true} -> {"current":{"exists":true,"version":"3f9a","chars":9000,"tokens":2250,"lines":80},"coverage":{"missing":["feedback-a.md"],"missing_total":1,"missing_shown":1,"broken":[],"broken_total":0,"broken_shown":0},"proposed":{"entries":81,"lines":90,"chars":8000,"tokens":1900,"overruns":[],"hook_chars":47,"shape":"plain","runway":9},"retrieval":{"current_top3":0.8,"proposed_top3":0.97,"checked":81,"skipped":0,"current_missing":1}}
{} -> {"mode":"dry_run","gates_pass":true,"gates":[],"report":{"proposed":{"tokens":1900,"hook_chars":47,"shape":"plain","runway":9},"retrieval":{"current_top3":0.8,"proposed_top3":0.97}}}
{"confirm":true,"max_drop":0.05} -> {"mode":"applied","gates_pass":true,"gates":[],"receipt":{"backup_path":"memory-archive/2026-12-01/MEMORY-150405.md","backup_sha256":"b1","new_sha256":"n1","bytes":8000}}
```
The first call is `memory_audit`. The second and the third calls are `memory_index-rebuild`.
The runbook `ukar-memory-archive` archives named memories in two runs. The first run only plans and rehearses. The second run needs the plan hash of the first run, and it prints the two rollback commands.
```text
ukar-cli runbook run ukar-memory-archive --yes
PLAN: 21 to archive (33726 bytes), 0 skipped
PLAN HASH: b66a61afc09e7e1d
RETRIEVAL top-3 current 94% proposed 96% (checked 69, skipped 0, no line now 0, minimum 90%)
RESULT: ok, nothing written (use -apply to replace the index)
MEMORY_ARCHIVE_PLAN_HASH=b66a61afc09e7e1d ukar-cli runbook run ukar-memory-archive --yes
ARCHIVED 21 files to memory-archive/2026-12-01/topics-190807
RESULT: index replaced (8001 bytes)
ROLLBACK: each command refuses to overwrite a change that was made after this run.
  index: node scripts/memory-archive.mjs rollback-index --memory-dir MEMORY --backup BACKUP --expect-sha SHA --confirm
  files: node scripts/memory-archive.mjs restore --manifest MANIFEST --memory-dir MEMORY --confirm
```

## memory-tools-errors
Status 400 means a bad request. A `min_top3` or a `max_drop` outside 0 to 1 gives 400. A path or any other field fails earlier, as a schema error.
Status 403 means that the core refused the call. The memory folder, the index or the archive folder leads outside the projects folder of Claude Code through a link. Or the Ollama server of the core is not local, and the tool sends no text. Do not retry the same call.
Status 404 means that the workspace has no memory folder. The message names the workspace, its root and the folder that the core looked for. Check the root of the workspace.
Status 409 means that the core stopped the write. The message lists each failed gate with its numbers, or it says that the index changed after the plan. Run a dry run, read the report, and call again.
One gate says that even the shortest hook does not fit. Then archive memories with the runbook `ukar-memory-archive`, or merge them, because no hook length helps.
Status 502 means that the embedding model failed. Check that Ollama runs and that the model embeddinggemma is installed. Status 504 means that the call took more than 120 seconds. Status 500 is a fault of the core. Report it.

## memory-tools-antipatterns
Do not write with `confirm` true before a dry run. Read the gates and the report first, because a write replaces the index.
Do not lower `min_top3` only to pass a gate. A low share means that index lines do not find their memories. Fix the descriptions of the memories first.
Do not run a rebuild while another session writes to the same memory folder. The tool refuses with 409 when the index changed after the plan, and the next rebuild picks up the new memory.
Do not call `memory_audit` with `verify` in a loop. Each call embeds all the memories.
Do not look for the text of a memory in an answer. The tools return names and numbers only. Open the memory file to read it.
Do not wait for a refusal. When `runway` is small, archive memories first with the runbook `ukar-memory-archive`, or merge them, because a shorter hook costs retrieval. Do not move memory files by hand. The runbook keeps each original in the archive folder and prints two rollback commands.
