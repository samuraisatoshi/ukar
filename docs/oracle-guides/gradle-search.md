title: "gradle.search - Search for a text pattern in a build.gradle file"
namespace: oracle
domain: tools
tags: [gradle, search, build.gradle, file, pattern]
related_tools: [gradle.get, gradle.set, gradle.list-deps, gradle.schema]
search_phrases:
  - "How can I search for a pattern inside a Gradle build file?"
  - "Find lines matching a regex in build.gradle via the API"
  - "Search Gradle file for text using gradle.search tool"
  - "Retrieve matching lines from a build.gradle given a pattern"

## gradle-search
The server exposes **gradle.search** as `POST /tools/gradle.search`.
It accepts JSON with `file_path` (path to a `build.gradle` file) and `pattern` (a case-insensitive text pattern).

The handler checks `file_path` against workspace group roots or the single base path with `pathsafe.ConfineToGroup`.
For a valid path, it calls `gradle.Search`, which returns matching lines and line numbers.
On success, the endpoint returns HTTP 200 with a JSON result body.
On failure, it returns an HTTP error status with an error message.

## gradle-search-parameters
| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `file_path` | string | yes | Path to the target `build.gradle` file. Must be non-empty and stay inside group roots or `GRADLE_BASE_PATH`. |
| `pattern` | string | yes | Text pattern for search. Matching ignores letter case. |

## gradle-search-example
```bash
curl -X POST http://localhost:8080/tools/gradle.search \
  -H "Content-Type: application/json" \
  -d '{
        "file_path": "projects/my-app/build.gradle",
        "pattern": "implementation"
      }'
```

**Expected response (HTTP 200)**
```json
{
  "result": [
    {"line": 12, "text": "implementation 'org.springframework.boot:spring-boot-starter'"},
    {"line": 45, "text": "testImplementation 'org.junit.jupiter:junit-jupiter-api'"}
  ]
}
```
The exact JSON shape depends on `gradle.Search`. The response holds the matches from that function.

## gradle-search-errors
| Condition | HTTP status | Message |
|-----------|-------------|---------|
| `file_path` missing or empty | 400 Bad Request | `file_path is required` |
| `file_path` outside allowed roots | 400 Bad Request | `invalid file_path` |
| `gradle.Search` returns an error (missing file or I/O error) | 422 Unprocessable Entity | Error string from `gradle.Search` |
| Invalid or unreadable JSON request body | 400 Bad Request | Error from `httputil.DecodeJSON` |

## gradle-search-antipatterns
- **Do not use GET instead of POST.** The router registers `POST` only. A GET request returns 404.
- **Do not omit `file_path` or send an empty string.** The handler returns HTTP 400 with `file_path is required` and skips file access.
- **Do not send an absolute path outside the workspace group.** `pathsafe.ConfineToGroup` rejects it with `invalid file_path`.
- **Do not expect 404 for missing files.** `gradle.Search` reports missing or unreadable files as errors, so the handler returns 422.
- **Do not assume case-sensitive matching.** Pattern matching ignores letter case.
