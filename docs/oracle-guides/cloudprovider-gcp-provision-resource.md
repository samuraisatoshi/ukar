title: "cloudprovider.gcp-provision-resource - Provision a GCP cloud resource via gcloud CLI"
namespace: oracle
domain: tools
tags: [gcp, gcloud, provision, compute-instance, storage-bucket, pubsub-topic, service-account, iam-binding, dry-run]
related_tools: []
search_phrases:
  - "How do I create a GCP compute instance with a tool?"
  - "Preview a GCP resource provisioning command without executing"
  - "Provision a storage bucket in GCP via CLI tool"
  - "Create a Pub/Sub topic on GCP using the cloudprovider tool"

## cloudprovider-gcp-provision-resource
Builds a `gcloud` command to create a supported GCP resource.
Supported types: `compute-instance`, `storage-bucket`, `pubsub-topic`, `service-account`, and `iam-binding`.
The tool inserts `resourceType`, `name`, `project`, optional `region`, and optional `config` into the command.

- When `dryRun` is `true`, the tool returns only the command string.
- When `dryRun` is `false`, the tool runs the command. Execution details stay outside this guide.
- The tool masks credential material before returning the command.

## cloudprovider-gcp-provision-resource-parameters
| Parameter | Type | Required | Default | Behavior when omitted |
| --- | --- | --- | --- | --- |
| **resourceType** | enum: `"compute-instance" \| "storage-bucket" \| "pubsub-topic" \| "service-account" \| "iam-binding"` | Yes | - | Returns a validation error. |
| **name** | string | Yes | - | Returns a validation error. |
| **project** | string | Yes | - | Returns a validation error. |
| **region** | string | No | - | Omits the `--region` flag. |
| **config** | record<string, string> (key-value map) | No | - | Omits extra flags (`--zone`, `--machine-type`, `--location`, `--member`, `--role`). |
| **dryRun** | boolean | No | `false` | Runs the command instead of returning only the command string. |

## cloudprovider-gcp-provision-resource-example
### Dry-run example: create a compute instance
```json
{
  "tool": "cloudprovider.gcp-provision-resource",
  "parameters": {
    "resourceType": "compute-instance",
    "name": "my-vm",
    "project": "my-gcp-project",
    "region": "europe-west3",
    "config": {
      "zone": "europe-west3-a",
      "machine-type": "e2-medium"
    },
    "dryRun": true
  }
}
```

Expected response (truncated):
```json
{
  "command": "gcloud compute instances create my-vm --project=my-gcp-project --region=europe-west3 --zone=europe-west3-a --machine-type=e2-medium",
  "dryRun": true
}
```

### Provision a storage bucket (real execution)
```json
{
  "tool": "cloudprovider.gcp-provision-resource",
  "parameters": {
    "resourceType": "storage-bucket",
    "name": "my-bucket",
    "project": "my-gcp-project",
    "config": {
      "location": "US"
    }
  }
}
```

Expected response contains the executed command and a success flag. Orchestration sets the exact shape.

## cloudprovider-gcp-provision-resource-errors
| Condition | HTTP Status | Message |
| --- | --- | --- |
| Missing `resourceType`, `name`, or `project` | 400 | Validation error: `"<field> is required"`. |
| Invalid `resourceType` | 400 | Validation error: `"Invalid resourceType, must be one of compute-instance, storage-bucket, pubsub-topic, service-account, iam-binding"`. |
| Non-boolean `dryRun` | 400 | Validation error: `"dryRun must be a boolean"`. |
| `config` is not a string-to-string map | 400 | Validation error: `"config must be a map of string keys to string values"`. |

Runtime errors (such as `gcloud` CLI failures) stay outside static analysis of this tool.

## cloudprovider-gcp-provision-resource-antipatterns
- **Omitting `resourceType`, `name`, or `project`**: Validation rejects the request. All three fields are mandatory.
- **Passing an unsupported `resourceType`**: Validation rejects the value. Use only the five listed types.
- **Relying on defaults for regional resources**: Compute instances often need `zone` or `region`. Omitting them can cause CLI failure.
- **Passing irrelevant keys in `config`**: The tool does not validate `config` key meanings. Command generation ignores extra keys.
- **Omitting `dryRun: true` during tests**: The tool runs the command immediately and can create real resources.
