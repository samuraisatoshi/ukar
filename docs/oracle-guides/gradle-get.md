title: "gradle.get - Read a named property value from a build.gradle file"
namespace: oracle
domain: tools
tags: [gradle, property, get, build, file, api]
related_tools: [gradle.set, gradle.search, gradle.list-deps, gradle.schema]
search_phrases:
  - "How do I read a property from a build.gradle file via API?"
  - "Get the version value from a Gradle file"
  - "Retrieve a Gradle property using gradle.get"
  - "What is the value of the 'group' key in my build.gradle?"

## gradle-get
The server exposes `gradle.get` as **POST /tools/gradle.get**.
It accepts JSON with `file_path` (path to a `build.gradle` file) and `key` (property name to read).

The handler validates both fields.
It checks that `file_path` stays inside the allowed Gradle roots.
Allowed roots use the configured `basePath` or the group roots from the `X-Ukar-Workspace` header.
Then the handler calls `gradle.Get`.

On success, the endpoint returns JSON with HTTP 200.
Validation errors return HTTP 400.
Domain errors from `gradle.Get` return HTTP 422 with the error message.

## gradle-get-parameters
| Parameter | Type | Required | Validation / Behavior |
|-----------|------|----------|-----------------------|
| `file_path` | string | yes | Must be a non-empty string. After trim, `pathsafe.ConfineToGroup` resolves the path inside allowed roots. Empty or out-of-root paths return **400 Bad Request** (`"file_path is required"` or `"invalid file_path"`). |
| `key` | string | yes | Must be a non-empty string after trim. Empty values return **400 Bad Request** (`"key is required"`). |

Note: Add the **`X-Ukar-Workspace`** header to select workspace group roots when a `GroupRootsResolver` exists.

## gradle-get-example
```bash
curl -X POST http://localhost/tools/gradle.get \
     -H "Content-Type: application/json" \
     -d '{
           "file_path": "myproject/build.gradle",
           "key": "version"
         }'
```

**Success response (HTTP 200)**
```json
{
  "value": "1.2.3"
}
```

**Error responses**

Missing `file_path` (HTTP 400):
```json
{
  "error": "file_path is required"
}
```

Invalid `file_path` outside allowed roots (HTTP 400):
```json
{
  "error": "invalid file_path"
}
```

Missing `key` (HTTP 400):
```json
{
  "error": "key is required"
}
```

Domain error from `gradle.Get` (HTTP 422):
```json
{
  "error": "<error message returned by gradle.Get>"
}
```

## gradle-get-errors
| Condition | HTTP status | Message |
|-----------|-------------|---------|
| `file_path` missing or empty | 400 Bad Request | `"file_path is required"` |
| `file_path` fails `pathsafe.ConfineToGroup` | 400 Bad Request | `"invalid file_path"` |
| `key` missing or empty | 400 Bad Request | `"key is required"` |
| `gradle.Get` returns an error (missing property or parse failure) | 422 Unprocessable Entity | Error string from `gradle.Get` |

## gradle-get-antipatterns
- **Do not pass an absolute path outside the allowed Gradle roots.** The handler rejects it with `invalid file_path`.
- **Do not omit `key` or `file_path`.** Missing fields return HTTP 400. The API uses no fallback defaults.
- **Do not use GET, PUT, or other HTTP methods.** The router registers this endpoint for POST only.
- **Do not rely on `X-Ukar-Workspace` without a `GroupRootsResolver`.** The handler ignores the header and confines paths to `basePath`.
- **Do not assume a fixed response field name.** The handler forwards the output from `gradle.Get`. Check the JSON shape at runtime.
