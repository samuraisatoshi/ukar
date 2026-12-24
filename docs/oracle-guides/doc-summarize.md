title: "doc.summarize — short triage summary of one file (overview, sections, fit)"
namespace: oracle
domain: tools
tags: [doc-summarize, summary, triage, overview, sections, fit, file]
related_tools: [doc.summarize, file.read, file.read-section, file.info, ref.read]
search_phrases:
  - "how do I get a short summary of a file before I read it"
  - "doc_summarize overview sections fit"
  - "which lines of a file answer my need"
  - "does this document hold what I need"

## doc-summarize
`doc_summarize` gives a short summary of one file, so that you can decide if you must read it. The answer is for triage only.
The tool calls POST /tools/doc.summarize on ukar-core. The core reads the file. For overview and fit, it asks a local model for the text and checks the result.
Use type `overview` for 3 to 5 sentences and one line on when to read the file. Type `sections` returns the headings or symbols, with a ref for each range, and it needs no model.
Use type `fit` when you have a need. Type `fit` says yes, partial or no, and it names the ranges to read.
Read the source before you act. The core refuses a sensitive file.

## doc-summarize-parameters
`target` is a string and it is required. It is a file path in the workspace, or a `ref:file:` ref of a file. A card ref or an Oracle ref is not valid.
`type` is a string and it is required. It is one of `overview`, `sections` or `fit`. The tool rejects any other value before the call.
`need` is a string. It is required for `fit`. Write what you look for in the file, in at most 500 characters. The other types do not need it.
The tool sends no `lang` and no `model_role`, so the core uses English and its default model. The answer is JSON.
Each answer holds `type`, `source_ref`, `source_hash` and `notice`. Overview adds `text` and `when_to_read`. Sections adds `sections`. Fit adds `need`, `verdict` and `read`.

## doc-summarize-example
The lines below show one call and the main fields of its answer for each type. Overview and fit answers also hold `model`, `ste` and `grounded`.
```text
{"target":"docs/oracle-guides/agent-health.md","type":"overview"} -> {"type":"overview","source_ref":"ref:file:docs/oracle-guides/agent-health.md","text":["The guide explains agent.health.","The endpoint records a heartbeat for one agent instance.","The call needs a load value and a token."],"when_to_read":"Read it when you must send a heartbeat.","notice":"triage only: read the source before you act"}
{"target":"docs/oracle-guides/agent-health.md","type":"sections"} -> {"type":"sections","source_ref":"ref:file:docs/oracle-guides/agent-health.md","sections":[{"title":"agent-health","range":{"start":11,"end":22},"ref":"ref:file:docs/oracle-guides/agent-health.md#L11-22"}],"notice":"triage only: read the source before you act"}
{"target":"docs/oracle-guides/agent-health.md","type":"fit","need":"how to send a heartbeat"} -> {"type":"fit","source_ref":"ref:file:docs/oracle-guides/agent-health.md","need":"how to send a heartbeat","verdict":"yes","read":[{"start":11,"end":22,"ref":"ref:file:docs/oracle-guides/agent-health.md#L11-22"}],"notice":"triage only: read the source before you act"}
```

## doc-summarize-errors
Status 400 means a bad request. Three causes give 400: a `fit` call with no `need`, a `need` over 500 characters, or a bad body.
A bad `type` or an empty `target` fails earlier, as a schema error. Fix the input and call again.
Status 403 means that the core refused the call. Three causes give 403. The file is sensitive. The path is outside the workspace. The model is a cloud model, and `docsummary_allow_cloud` is false. Do not retry the same call.
Status 404 means that the core did not find the file. Check the path with `file_info`. Status 500 is a fault of the core. Report it.
Status 502 means that the model call failed. Retry one time. If it fails again, read the file with `file_read` or `file_read-section`.

## doc-summarize-antipatterns
Do not act on a summary without the source. The answer is for triage only, and a summary can miss a detail or a limit. Open the ranges with `ref_read` first.
Do not use `fit` for a document that you must read in full anyway. An example is a file that you will edit. The call adds cost and no value.
Do not ask for a summary of a file that is already in your context. You already have the text, so the call adds cost and no value.
Do not pass a card ref or an Oracle ref. The tool supports only files now. Use the card tools or `rag_oracle-search` for them.
