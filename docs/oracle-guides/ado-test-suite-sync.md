title: "ado.test-suite-sync - Scan a directory for test functions and create Test Cases in an Azure DevOps Test Suite"
namespace: oracle
domain: tools
tags: [azure, devops, test, suite, sync, typescript, python, csharp, go, java, kotlin]
related_tools: [ado.test-plan-create]
search_phrases:
  - "How do I sync my test files to an Azure DevOps test suite?"
  - "Create test cases in Azure DevOps from a local test directory"
  - "Sync TypeScript/Python tests to an existing Azure DevOps test plan"

## ado-test-suite-sync
`ado.test-suite-sync` scans a directory for test functions and creates Test Cases in an Azure DevOps Test Suite.
Supported languages are TypeScript, Python, C#, Go, and Java/Kotlin.
The operation is idempotent: it skips any test case that already exists in the target suite.
Create the Test Plan and Test Suite first (for example, with `ado.test-plan-create`).
Pass an optional `org` and `stack` hint to speed up language detection.

## ado-test-suite-sync-parameters
| Parameter | Type | Required | Description |
|---|---|---|---|
| `org` | string | optional | Azure DevOps organization. Defaults to the configured user organization if omitted. |
| `project` | string | **required** | Azure DevOps project name or identifier. |
| `plan_id` | integer (number) | **required** | Test Plan ID from `ado.test-plan-create`. |
| `suite_id` | integer (number) | **required** | Test Suite ID inside the plan from `ado.test-plan-create`. |
| `test_dir` | string | **required** | Absolute path to the local directory with test files. |
| `stack` | string | optional | Language hint: `'typescript'`, `'python'`, `'csharp'`, `'java'`, or `'go'`. Auto-detects if omitted. |

If a required parameter is missing, Zod validation rejects the request before processing starts.

## ado-test-suite-sync-example
**Request (JSON payload):**

```json
{
  "org": "my-organization",
  "project": "my-project",
  "plan_id": 12,
  "suite_id": 34,
  "test_dir": "/Users/alice/repos/my-service/tests",
  "stack": "typescript"
}
```

**Typical response (partial, indicating successful sync):**

```json
{
  "created_cases": 8,
  "skipped_cases": 2,
  "message": "Sync completed. New test cases were added to suite 34."
}
```

Note: The exact response shape depends on the implementation.
This example reflects the outcome described in the tool definition.

## ado-test-suite-sync-errors
| Condition | HTTP Status | Message (from validation) |
|---|---|---|
| Missing required field (`project`, `plan_id`, `suite_id`, or `test_dir`) | `400 Bad Request` | `"project" is required` (or the missing field name) |
| Field type mismatch (for example, `plan_id` as a string) | `400 Bad Request` | `"plan_id" must be a number` |
| Invalid `stack` value | `400 Bad Request` | `"stack" must be one of "typescript", "python", "csharp", "java", "go"` |
| `test_dir` missing or not an absolute path | `400 Bad Request` | `"test_dir" must be an absolute path to an existing directory` |

Note: Exact error messages follow Zod validation output from `inputSchema`.

## ado-test-suite-sync-antipatterns
- Do not omit `plan_id` or `suite_id`. The tool needs both IDs to locate the target suite and fails validation without them.
- Do not pass a relative path for `test_dir`. The schema rejects relative paths.
- Do not rely on auto-detection for mixed or unusual stacks. Set `stack` explicitly so the tool does not miss test cases.
- Do not run this tool before `ado.test-plan-create`. The tool needs existing plan and suite IDs.
