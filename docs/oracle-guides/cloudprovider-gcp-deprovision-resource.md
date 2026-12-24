title: "cloudprovider.gcp-deprovision-resource - Delete a GCP cloud resource via gcloud CLI"
namespace: oracle
domain: tools
tags: [gcp, deprovision, compute-instance, storage-bucket, pubsub-topic, service-account]
related_tools: []
search_phrases:
  - "How can I delete a GCP compute instance using the cloudprovider tool?"
  - "Delete a storage bucket from a GCP project with the gcp-deprovision-resource tool"
  - "Delete a Pub/Sub topic in GCP via the oracle tool"
  - "What parameters are required to deprovision a GCP service account?"

## cloudprovider-gcp-deprovision-resource
Deletes a GCP cloud resource with the `gcloud` CLI.
The tool supports four resource types: `compute-instance`, `storage-bucket`, `pubsub-topic`, and `service-account`.
Set the resource name and the GCP project ID.

## cloudprovider-gcp-deprovision-resource-parameters
- **resourceType** (enum, required): GCP resource type to delete. Allowed values: `compute-instance`, `storage-bucket`, `pubsub-topic`, `service-account`.
- **name** (string, required): Resource name.
- **project** (string, required): GCP project ID.

## cloudprovider-gcp-deprovision-resource-example
```bash
curl -X POST https://api.example.com/tools/cloudprovider.gcp-deprovision-resource \
  -H "Content-Type: application/json" \
  -d '{
        "resourceType": "compute-instance",
        "name": "my-vm-instance",
        "project": "my-gcp-project"
      }'
```
Expected response on success:
```json
{
  "success": true,
  "message": "Resource deprovisioned successfully."
}
```

## cloudprovider-gcp-deprovision-resource-errors
- **Missing required parameter**: HTTP 400. The response names the missing field (for example, `"resourceType is required"`).
- **Invalid `resourceType` value**: HTTP 400. The response lists the allowed enum values.

## cloudprovider-gcp-deprovision-resource-antipatterns
- **Omitting required fields** (`resourceType`, `name`, `project`): Input validation rejects the request before running the CLI.
- **Passing an unsupported `resourceType`**: Validation fails. The tool handles only the four listed resource types.
- **Passing an empty `name` or `project`**: Schema validation treats empty strings as missing and returns HTTP 400.
