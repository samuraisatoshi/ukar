title: "oracle.reindex-status - poll the result of the last oracle.reindex run"
namespace: oracle
domain: tools
tags: [reindex, status, oracle, rag, polling]
related_tools: [oracle.reindex]
search_phrases:
  - "How can I check if oracle.reindex is still running?"
  - "Result of the last oracle.reindex operation"
  - "Did the oracle RAG reindex finish successfully?"
  - "oracle.reindex-status response format"

## oracle-reindex-status

`oracle.reindex-status` reports the state of the background RAG index rebuild (`oracle.reindex`). It returns `running` to show if a rebuild is active. When a prior run finishes, it returns `last_finished`, any `last_error`, and `last_result`.

The handler reads these values from an in-memory struct protected by a mutex. The data reflects only the latest background job in memory.

## oracle-reindex-status-parameters

This endpoint takes no input parameters. The schema is an empty `z.object({})`. Send an empty JSON object (`{}`) or omit the body.

## oracle-reindex-status-example

### Request

```http
POST /tools/oracle.reindex-status HTTP/1.1
Content-Type: application/json

{}
```

### Possible responses

While a reindex is running:

```json
{
  "running": true
}
```

After a successful reindex run:

```json
{
  "running": false,
  "last_finished": "2024-08-22T14:35:12Z",
  "last_result": {
    "indexed_files": 123,
    "chunks_created": 456,
    "chunks_removed": 78,
    "violations_skipped": ["file1.txt", "file2.txt"]
  },
  "violations_skipped_count": 2
}
```

After a failed reindex run:

```json
{
  "running": false,
  "last_finished": "2024-08-22T14:35:12Z",
  "last_error": "embedding service unavailable"
}
```

`oracleapp.ReindexResult` defines the exact fields inside `last_result`. The TypeScript registration lists `indexed_files`, `chunks_created`, `chunks_removed`, and `violations_skipped`.

## oracle-reindex-status-errors

The handler always returns `200 OK` with a JSON payload. It emits no custom error codes. The generic HTTP layer handles client errors such as malformed JSON.

## oracle-reindex-status-antipatterns

- Do not poll too fast. The endpoint is cheap, but many calls per second add load. Poll every `1` to `2` seconds instead.
- Do not assume `last_result` always exists. After a failed run, the response omits `last_result` and sets `last_error`. Check for `last_result` before reading its fields.
- Do not parse `last_finished` as plain text. The server formats it with `time.RFC3339`. Use an RFC3339 parser.
