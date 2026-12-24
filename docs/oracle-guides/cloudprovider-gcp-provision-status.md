title: "cloudprovider.gcp-provision-status - Check whether a GCP cloud resource exists"
namespace: oracle
domain: tools
tags: [gcp, cloud, provision, status, resource, check]
related_tools: []
search_phrases:
  - "How can I check if a GCP compute instance exists?"
  - "Verify existence of a GCP storage bucket"
  - "Is my GCP Pub/Sub topic provisioned?"

## cloudprovider-gcp-provision-status
Checks whether a specific Google Cloud Platform (GCP) resource exists.
Returns a JSON object with `ok: true` when the resource exists.
Returns `ok: false` when the resource does not exist or when lookup fails.

Supported GCP resource types:
- `compute-instance`
- `storage-bucket`
- `pubsub-topic`
- `service-account`

Supply the resource name and the GCP project ID.

## cloudprovider-gcp-provision-status-parameters
| Parameter | Type | Required | Description |
| --- | --- | --- | --- |
| `resourceType` | enum `"compute-instance" \| "storage-bucket" \| "pubsub-topic" \| "service-account"` | Yes | GCP resource type to check |
| `name` | string | Yes | Name of the resource to check |
| `project` | string | Yes | GCP project ID |

Omitting any required parameter fails validation and returns a client error (see Errors).

## cloudprovider-gcp-provision-status-example
```bash
curl -X POST https://api.example.com/tools/cloudprovider.gcp-provision-status \
  -H "Content-Type: application/json" \
  -d '{
        "resourceType": "compute-instance",
        "name": "my-vm-instance",
        "project": "my-gcp-project"
      }'
```

Expected response when the resource exists:
```json
{
  "ok": true
}
```

Expected response when the resource does not exist or lookup fails:
```json
{
  "ok": false
}
```

## cloudprovider-gcp-provision-status-errors
| Condition | HTTP Status | Message |
| --- | --- | --- |
| Missing `resourceType`, `name`, or `project` | 400 Bad Request | Validation error naming the missing fields |
| Invalid `resourceType` | 400 Bad Request | Validation error naming unsupported resource type |

The tool hides internal GCP errors and returns `ok: false`.

## cloudprovider-gcp-provision-status-antipatterns
- **Passing an unsupported `resourceType`**: Use only the four listed enum values. Other values trigger a validation error.
- **Omitting required fields**: All three parameters are mandatory. Omission returns HTTP 400, not `ok: false`.
- **Expecting detailed error text**: Failed GCP checks return only `{ "ok": false }` without the underlying error code.
- **Reusing payloads across projects without changing `project`**: Lookup checks only the supplied project ID. A wrong project returns a false `ok: false`.
