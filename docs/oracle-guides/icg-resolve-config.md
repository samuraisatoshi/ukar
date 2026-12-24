title: "icg.resolve-config - Derive config values for an environment from ICG graph outputs"
namespace: oracle
domain: tools
tags: [icg, config, resolution, graph, env, manifest]
related_tools: []
search_phrases:
  - "How do I derive environment config values from the ICG graph?"
  - "Resolve configuration keys with icg.resolve-config"
  - "Get resolved and unresolved config keys for an environment"
  - "What does icg.resolve-config return for an env?"

## icg-resolve-config
The `icg.resolve-config` tool queries the Infrastructure Configuration Graph (ICG) for one environment.
It derives configuration values from the graph outputs.
The tool replaces manual manifest entries with lookups in the value-source catalog.
Examples include `VPC_CONNECTOR<-vpc_connector.name`, `CLOUD_NAT_IP<-nat.address`, and `REDIS_HOST<-redis.host`.

The response JSON has two top-level fields:
- `resolved`: object that maps configuration keys to derived values.
- `unresolved`: array of keys with no source resource in the graph. Declare these resources before deployment.

The endpoint accepts HTTP `POST` requests at `/tools/icg.resolve-config`.

## icg-resolve-config-parameters
| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `env` | string | Yes | Target environment name, such as `"dev"` or `"prod"`. The tool resolves values only for this environment. |

## icg-resolve-config-example
### Request

```bash
curl -X POST http://localhost:8080/tools/icg.resolve-config \
  -H "Content-Type: application/json" \
  -d '{
        "env": "prod"
      }'
```

### Successful response

```json
{
  "resolved": {
    "VPC_CONNECTOR": "my-vpc-connector",
    "CLOUD_NAT_IP": "34.123.45.67",
    "REDIS_HOST": "redis-prod.example.com"
  },
  "unresolved": [
    "DATABASE_URL",
    "CACHE_ENDPOINT"
  ]
}
```

In this example, the tool finds values for `VPC_CONNECTOR`, `CLOUD_NAT_IP`, and `REDIS_HOST`.
It finds no source resources for `DATABASE_URL` and `CACHE_ENDPOINT`, so it lists them in `unresolved`.

## icg-resolve-config-errors
The provided source defines no explicit error responses for this endpoint.
The code does not document concrete HTTP status codes or error messages.

## icg-resolve-config-antipatterns
| Antipattern | Reason to avoid |
|-------------|-----------------|
| Typing config values manually instead of calling `icg.resolve-config` | Manual values can drift from the graph and cause deployment failures. |
| Ignoring the `unresolved` list | Each unresolved key marks a missing graph resource. Missing resources cause runtime failures. |
| Sending an empty or missing `env` field | `env` is mandatory. Omitting it causes the handler to reject the request. |
