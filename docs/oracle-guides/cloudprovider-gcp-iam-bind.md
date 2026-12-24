title: "cloudprovider.gcp-iam-bind - Add an IAM policy binding on a GCP project or resource"
namespace: oracle
domain: tools
tags: [gcp, iam, bind, policy, cloudprovider]
related_tools: []
search_phrases:
  - "How do I bind a service account to a role on a GCP project?"
  - "Add an IAM policy binding for a GCP resource using the cloudprovider tool"
  - "Bind a member to a role in GCP via the cloudprovider.gcp-iam-bind tool"

## cloudprovider-gcp-iam-bind
Adds an IAM policy binding on a GCP project or resource.
Provide the IAM member (for example, a service account), the role, and the target resource (for example, `projects/my-project`).
The tool masks credential material in the request.

## cloudprovider-gcp-iam-bind-parameters
- **member** (string, required): IAM member to bind, for example `serviceAccount:sa@project.iam.gserviceaccount.com`.
- **role** (string, required): IAM role to assign, for example `roles/storage.objectViewer`.
- **resource** (string, required): Target GCP resource path, for example `projects/my-project`.

## cloudprovider-gcp-iam-bind-example
```json
{
  "member": "serviceAccount:sa@my-project.iam.gserviceaccount.com",
  "role": "roles/storage.objectViewer",
  "resource": "projects/my-project"
}
```
Expected result: the tool confirms the new binding. The runtime environment sets the exact response format.

## cloudprovider-gcp-iam-bind-errors
- Missing any required field (`member`, `role`, or `resource`) triggers an input schema validation error.
- The surrounding framework supplies the HTTP status code and error message.

## cloudprovider-gcp-iam-bind-antipatterns
- **Omitting required parameters**: Validation fails immediately. Supply all three fields.
- **Passing malformed `member` strings**: Schema validation checks only string type. A bad format causes the GCP API call to fail.
- **Using invalid `resource` paths**: The tool assumes a valid GCP resource path. Bad paths cause GCP errors.
