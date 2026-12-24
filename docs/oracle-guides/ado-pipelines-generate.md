title: "ado.pipelines-generate - Generate Azure DevOps pipeline YAML files for a workspace"
namespace: oracle
domain: tools
tags: [azure, devops, pipelines, yaml, ci, cd, dagger]
related_tools: []
search_phrases:
  - "How can I generate Azure DevOps pipeline YAML files for my repository?"
  - "Create azure-pipelines.yml and azure-pipelines-branch.yml automatically"
  - "Generate CI/CD pipelines for a workspace using a tool"
  - "What command writes Azure DevOps pipeline files to my project directory?"

## ado-pipelines-generate
`ado.pipelines-generate` creates standard Azure DevOps pipeline YAML files for a workspace.
It writes two files to `workspace_dir`:
- `azure-pipelines-branch.yml`: CI pipeline for `feature/*` branches.
- `azure-pipelines.yml`: CD pipeline for `main` and `master`.

The tool returns the absolute paths of both files.
It also returns instructions to create an Azure DevOps Variable Group for the pipelines.
Use optional parameters to set the Variable Group name (`workspace_name`), Dagger stack (`stack`), deployment target (`deploy_target`), and Kanban card ID (`card_id`).
The tool expects a JSON payload that matches the `inputSchema` in the source code.

## ado-pipelines-generate-parameters
| Parameter | Type | Required | Default if omitted | Description |
|---|---|---|---|---|
| `workspace_dir` | string | **yes** | - | Absolute path to the workspace directory where the tool writes both YAML files. |
| `workspace_name` | string | no | Basename of `workspace_dir` | Workspace name that sets the Variable Group name. |
| `stack` | string | no | `"go"` | Dagger stack name for the pipelines (for example: `go`, `typescript-plugin`, `python`). |
| `deploy_target` | string | no | - | Deployment target ID for Variable Group instructions (for example: `gcp-cloud-run`, `aws-ecs`, `azure-container-apps`). |
| `card_id` | string | no | - | Kanban card ID to embed in the release pipeline for traceability (for example: `CD-042`). |

## ado-pipelines-generate-example
**Request (HTTP `POST`):**

```json
{
  "workspace_dir": "/absolute/path/to/my-workspace",
  "workspace_name": "my-service",
  "stack": "typescript-plugin",
  "deploy_target": "azure-container-apps",
  "card_id": "CD-042"
}
```

**Typical response (JSON):**

```json
{
  "files": [
    "/absolute/path/to/my-workspace/azure-pipelines-branch.yml",
    "/absolute/path/to/my-workspace/azure-pipelines.yml"
  ],
  "variable_group_instructions": "Create a Variable Group named 'my-service-vg' in Azure DevOps and add the required secrets as described ..."
}
```

Note: The source does not lock the exact JSON response keys.
The tool guarantees only file paths and Variable Group setup instructions.

## ado-pipelines-generate-errors
| Condition | HTTP Status | Message (typical) |
|---|---|---|
| `workspace_dir` missing or not a string | `400 Bad Request` | `"workspace_dir" is required` (Zod validation error) |
| `workspace_dir` not an absolute path (runtime check) | `400 Bad Request` | `"workspace_dir must be an absolute path"` |
| Malformed JSON payload | `400 Bad Request` | `"Invalid JSON payload"` |
| File write failure (for example, permission denied) | `500 Internal Server Error` | `"Failed to write pipeline files: <error details>"` |

The schema definition (`z.string().describe(...)`) confirms only the first error directly.
The other rows show typical runtime outcomes.

## ado-pipelines-generate-antipatterns
- Do not omit `workspace_dir`. The tool needs an absolute directory path and rejects missing values.
- Do not pass a relative path for `workspace_dir`. Relative paths can cause file write failures.
- Do not assume the tool creates Azure DevOps resources. It writes only the two YAML files and returns setup text.
- Do not rely on fixed JSON response keys beyond file paths and instructions. Read the returned fields dynamically.
- Do not run concurrent calls against the same `workspace_dir`. Parallel writes can overwrite files.
