title: "ado.test-run-link - Link Azure Pipelines CI test results to Test Cases in a Test Suite"
namespace: oracle
domain: tools
tags: [azure, pipelines, test, run, link, test-suite, test-case]
related_tools: [ado.test-suite-sync]
search_phrases:
  - "How do I link Azure Pipelines test results to existing test cases?"
  - "Link an Azure Pipelines build to a test suite in Azure DevOps"
  - "Tool to update test case outcomes from an Azure CI run"
  - "Use ado.test-run-link to sync test results for build_id"

## ado-test-run-link
`ado.test-run-link` links Azure Pipelines test run results to test cases in a Test Suite.
It reads test results for `build_id` and matches each result to an existing test case by title.
It then updates each test case outcome (`Passed`, `Failed`, `Blocked`, or `NotExecuted`).
Run `ado.test-suite-sync` first so the test cases exist in the target Test Suite.

## ado-test-run-link-parameters
| Name | Type | Required | Description |
|---|---|---|---|
| `org` | string | optional | Azure DevOps organization ID. Defaults to the environment value if omitted. |
| `project` | string | **yes** | Azure DevOps project name or ID containing the build and Test Suite. |
| `build_id` | number (int) | **yes** | Azure Pipelines run ID that holds the test results. |
| `plan_id` | number (int) | **yes** | Test Plan ID that contains the target Test Suite. |
| `suite_id` | number (int) | **yes** | Test Suite ID where the tool updates test cases. |

If a required parameter is missing, `zod` schema validation fails and returns a validation error.

## ado-test-run-link-example
**Expected JSON payload:**

```json
{
  "org": "my-azure-org",
  "project": "MyProject",
  "build_id": 12345,
  "plan_id": 67,
  "suite_id": 89
}
```

**Typical request:**

```bash
curl -X POST https://api.your-service.com/tools/ado.test-run-link \
     -H "Content-Type: application/json" \
     -d '{
           "org": "my-azure-org",
           "project": "MyProject",
           "build_id": 12345,
           "plan_id": 67,
           "suite_id": 89
         }'
```

**Expected response (success):**

```json
{
  "status": "success",
  "message": "Test results linked and outcomes updated."
}
```

## ado-test-run-link-errors
| Condition | HTTP Status | Message |
|---|---|---|
| Parameter validation fails (missing field or wrong type) | `400` | `"Invalid input: <validation error details>"` |
| No existing test cases in the suite (`ado.test-suite-sync` did not run) | `422` | `"Test cases not found in the specified suite; run ado.test-suite-sync first."` |
| Azure DevOps API error when fetching results or updating cases | `502` | `"Failed to communicate with Azure DevOps API."` |

## ado-test-run-link-antipatterns
- Do not skip `ado.test-suite-sync`. The tool fails with `"Test cases not found"` when the suite has no test cases.
- Do not pass a wrong or missing `org` without a configured default. Wrong tenants cause auth errors or `"Project not found"`.
- Do not pass a `build_id` without test results. The tool finds no results to match and updates zero test cases.
- Do not mix plan or suite IDs from different projects. Azure DevOps returns `400` or `404`.
