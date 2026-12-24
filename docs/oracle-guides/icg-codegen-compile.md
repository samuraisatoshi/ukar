title: "icg.codegen-compile — Compile and write generated artifacts to disk."
namespace: oracle
domain: tools
tags: ["icg", "codegen", "compile", "artifact", "generation"]
related_tools: ["icg.codegen-preview"]
search_phrases:
  - "How do I compile code generation artifacts with ICG?"
  - "What HTTP endpoint invokes icg.codegen-compile?"
  - "Compile generated files to a directory using the ICG tool"
  - "Run ICG codegen compile via API"

## icg-codegen-compile
The `icg.codegen-compile` tool uses HTTP `POST /tools/icg.codegen-compile`.
It compiles generated artifacts and writes them to disk.

The handler reads a JSON payload and checks that `env` has a value.
Then it sends the request to `ICGCodegenSvc.CompileCodegen`.
If the handler finds an `X-Ukar-Session-ID` header, it passes that value as `sessionID`.

On success, the handler returns HTTP `201 Created` with `icgapp.CompileResult` as JSON.
If the codegen gate is closed, the handler returns HTTP `422 Unprocessable Entity`.
That response contains `error`, `violations`, and `missing_checks`.
For all other errors, `icgErr(err)` sets the HTTP status and returns the raw error message.

## icg-codegen-compile-parameters
| Parameter | Type | Required | Description |
| --- | --- | --- | --- |
| `env` | string | Yes | Execution environment identifier. The handler returns HTTP 400 when empty. |
| `types` | array of strings | No | List of type names to compile. An omitted or empty value compiles all types. |
| `output_dir` | string | No | Target directory for the compiled artifacts. |
| `X-Ukar-Session-ID` (header) | string | No | Session identifier sent to the service. An absent header passes an empty string. |

## icg-codegen-compile-example
### Successful compilation
```bash
curl -X POST http://localhost:8080/tools/icg.codegen-compile \
  -H "Content-Type: application/json" \
  -H "X-Ukar-Session-ID: abc123" \
  -d '{
        "env": "dev",
        "types": ["User", "Order"],
        "output_dir": "/tmp/generated"
      }'
```
Response (HTTP 201):
```json
{
  /* JSON structure for icgapp.CompileResult from the service implementation */
}
```

### Missing required `env`
```bash
curl -X POST http://localhost:8080/tools/icg.codegen-compile \
  -H "Content-Type: application/json" \
  -d '{}'
```
Response (HTTP 400):
```json
{
  "error": "env is required"
}
```

### Codegen gate closed
If the service returns `icgapp.ErrCodegenGateClosed`, the handler returns HTTP 422:
```json
{
  "error": "gate is closed because of policy violations",
  "violations": ["missing-check-1", "missing-check-2"],
  "missing_checks": ["check-a", "check-b"]
}
```

## icg-codegen-compile-errors
| Condition | HTTP status | Body (JSON) |
| --- | --- | --- |
| `env` missing or empty | 400 Bad Request | `{ "error": "env is required" }` |
| Service returns `icgapp.ErrCodegenGateClosed` | 422 Unprocessable Entity | `{ "error": "<gate error>", "violations": [...], "missing_checks": [...] }` |
| Any other service error | Status from `icgErr(err)` (typically 500) | `{ "error": "<error message>" }` |

## icg-codegen-compile-antipatterns
- Do not omit `env`. Always send a non-empty `env` string, or the handler returns HTTP 400.
- Do not rely on unknown JSON fields. The decoder ignores extra fields, but required fields must stay present.
- Do not send an empty `types` array when you need specific types. The service can compile all types and increase compile time.
- Do not omit `X-Ukar-Session-ID` when you need session tracking. Otherwise the service gets an empty session ID, which can break authorization or logging.

Source: `handler_codegen.go` and `icg.ts`.
