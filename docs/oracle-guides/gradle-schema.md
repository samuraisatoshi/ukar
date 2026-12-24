title: "gradle.schema - Return the structural schema of a build.gradle file"
namespace: oracle
domain: tools
tags: [gradle, schema, build, file, inspection]
related_tools: []
search_phrases:
  - "how do I get the schema of a Gradle build file via the API"
  - "retrieve top-level sections of build.gradle using gradle.schema"
  - "list plugins and dependencies keys from a Gradle file"

## gradle-schema
`gradle.schema` is an HTTP POST endpoint (`/tools/gradle.schema`) that returns the structural schema of a `build.gradle` file.
The handler (`handleSchema`) reads `file_path` from the JSON body.
It validates the path against the caller's allowed group roots.
Then it calls `gradle.Schema` with the resolved absolute path.
On success, it returns the JSON output from `gradle.Schema`.
On failure, it returns an error JSON object.

## gradle-schema-parameters
| Name | Type | Required | Behavior if missing / invalid |
|------|------|----------|-------------------------------|
| `file_path` | string | **yes** | Empty or whitespace returns `400 Bad Request` with **"file_path is required"**.<br>A path that fails `pathsafe.ConfineToGroup` returns `400 Bad Request` with **"invalid file_path"**. |

## gradle-schema-example
**Request**

```http
POST /tools/gradle.schema HTTP/1.1
Content-Type: application/json

{
  "file_path": "projects/sample/build.gradle"
}
```

**Success response (200 OK)**

```json
{
  "note": "gradle.Schema defines the exact JSON structure for the file."
}
```

**Error response - missing file_path (400)**

```json
{
  "error": "file_path is required"
}
```

**Error response - invalid file_path (400)**

```json
{
  "error": "invalid file_path"
}
```

**Error response - domain error (422)**

```json
{
  "error": "<error message from gradle.Schema>"
}
```

## gradle-schema-errors
| Condition | HTTP status | Message |
|-----------|-------------|---------|
| `file_path` absent or empty | 400 Bad Request | `"file_path is required"` |
| `file_path` fails confinement to allowed roots | 400 Bad Request | `"invalid file_path"` |
| `gradle.Schema` returns an error (missing file or parse failure) | 422 Unprocessable Entity | Error message from the domain layer |

## gradle-schema-antipatterns
- **Do not omit `file_path`.** The handler rejects the request before file access. Always send a non-empty string.
- **Do not pass a path outside the workspace group.** The handler rejects it with `invalid file_path`. Keep paths inside `GRADLE_BASE_PATH` or the workspace group roots.
- **Do not assume a fixed response format.** `gradle.Schema` defines the JSON fields. Expect only top-level sections and property keys.
- **Do not send a GET request.** The endpoint accepts POST only.
