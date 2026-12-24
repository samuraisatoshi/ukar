title: "gradle.list-deps - List all dependency declarations in a build.gradle file"
namespace: oracle
domain: tools
tags: [gradle, dependencies, list-deps, build.gradle, parsing]
related_tools: [gradle.get, gradle.set, gradle.search, gradle.schema]
search_phrases:
  - "How can I list dependencies from a build.gradle file via the API?"
  - "Show all Gradle dependencies in a project"
  - "Retrieve group:name:version list from a Gradle build file"
  - "List deps in a Gradle file using Ukar tool"

## gradle-list-deps
The **gradle.list-deps** tool reads a `build.gradle` file at `file_path`.
It returns each dependency declaration as group, name, and version.
It runs a stateless filesystem read inside the Gradle base path or workspace group roots.
The handler returns errors from `gradle.ListDeps` as HTTP 422 responses.

## gradle-list-deps-parameters
| Name | Type | Required | Behavior when missing / invalid |
|------|------|----------|---------------------------------|
| `file_path` | string | Yes | Empty or whitespace returns **400 Bad Request** with `file_path is required`.<br>A path outside allowed group roots returns **400 Bad Request** with `invalid file_path`. |

## gradle-list-deps-example
```http
POST /tools/gradle.list-deps HTTP/1.1
Content-Type: application/json

{
  "file_path": "myapp/build.gradle"
}
```

**Success response (HTTP 200)**
The body holds the JSON data from `gradle.ListDeps`.
Its structure depends on `gradle.ListDeps` and typically contains a list of dependency objects.

**Error responses**

Missing `file_path`:
```http
HTTP/1.1 400 Bad Request
Content-Type: application/json

{
  "error": "file_path is required"
}
```

Invalid `file_path` outside allowed roots:
```http
HTTP/1.1 400 Bad Request
Content-Type: application/json

{
  "error": "invalid file_path"
}
```

Domain error during parse (for example, invalid Gradle syntax):
```http
HTTP/1.1 422 Unprocessable Entity
Content-Type: application/json

{
  "error": "<error message from gradle.ListDeps>"
}
```

## gradle-list-deps-errors
| Condition | HTTP Status | Message |
|-----------|-------------|---------|
| `file_path` omitted or empty | 400 Bad Request | `file_path is required` |
| `file_path` fails confinement to group roots | 400 Bad Request | `invalid file_path` |
| `gradle.ListDeps` returns an error (for example, parse failure) | 422 Unprocessable Entity | Error string from `gradle.ListDeps` |

## gradle-list-deps-antipatterns
- **Do not omit `file_path`.** The handler rejects the request before filesystem access. Pass a non-empty path.
- **Do not use absolute paths or `..` traversal.** `pathsafe.ConfineToGroup` blocks them and returns `invalid file_path`. Keep paths inside the Gradle base path or workspace group roots.
- **Do not assume a fixed response schema.** The tool forwards whatever `gradle.ListDeps` returns. Treat the response as opaque JSON unless documented elsewhere.
- **Do not send very large files without care.** The handler reads the whole file to parse dependencies. Large Gradle files increase latency and memory use.
