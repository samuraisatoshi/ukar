title: "gradle.set - Write or update a property in a build.gradle file"
namespace: oracle
domain: tools
tags: [gradle, build, java, properties, file]
related_tools: []
search_phrases:
  - "How do I set a property in a Gradle build file via the API?"
  - "Update a key/value pair in build.gradle using gradle.set"
  - "Write a new value to a Gradle property through HTTP POST"

## gradle-set
`gradle.set` is an HTTP POST endpoint (`/tools/gradle.set`) that writes or updates a property in a `build.gradle` file.
The handler validates the JSON payload.
It resolves `file_path` inside the Gradle base directory or the group root from `GroupRootsResolver`.
Then it calls `gradle.Set` to update the file.
On success, it returns the JSON output of `gradle.Set` with HTTP 200.
On failure, it returns an HTTP error status with an error message.

## gradle-set-parameters
| Parameter | Type | Required | Behavior when missing / invalid |
|-----------|------|----------|---------------------------------|
| `file_path` | string | yes | Non-empty, path-safe string inside allowed Gradle roots. Empty values return **400 Bad Request** `file_path is required`. Out-of-root paths return **400 Bad Request** `invalid file_path`. |
| `key` | string | yes | Name of the Gradle property. Must be non-empty. Empty values return **400 Bad Request** `key is required`. |
| `value` | string | yes | New property value. Must be a string. The handler accepts an empty string and writes it as the value. |

## gradle-set-example
```bash
curl -X POST http://localhost:8080/tools/gradle.set \
  -H "Content-Type: application/json" \
  -d '{
        "file_path": "projectA/build.gradle",
        "key": "version",
        "value": "1.2.3"
      }'
```

**Success response (HTTP 200)**
```json
{
  "message": "property set",
  "file": "projectA/build.gradle",
  "key": "version",
  "value": "1.2.3"
}
```
The exact JSON shape depends on `gradle.Set`. This example shows a typical success payload.

## gradle-set-errors
| Condition | HTTP status | Message |
|-----------|-------------|---------|
| `file_path` missing or empty | 400 Bad Request | `file_path is required` |
| `file_path` fails confinement to allowed roots | 400 Bad Request | `invalid file_path` |
| `key` missing or empty | 400 Bad Request | `key is required` |
| `gradle.Set` returns an error (I/O or parse failure) | 422 Unprocessable Entity | Error string from `gradle.Set` |
| Invalid JSON payload (`httputil.DecodeJSON`) | 400 Bad Request | Decoder error message |

## gradle-set-antipatterns
- **Do not pass an absolute path outside the allowed base or group roots.** The handler rejects it with `invalid file_path`. Use paths relative to the allowed root.
- **Do not omit `key` or `file_path`.** Both fields are mandatory. Missing fields return HTTP 400.
- **Do not expect this endpoint to create a missing file.** `gradle.Set` edits an existing file. A missing file returns HTTP 422 from the domain layer.
- **Do not assume a fixed JSON response structure.** `gradle.Set` defines the response fields. Check HTTP 200 for success.
