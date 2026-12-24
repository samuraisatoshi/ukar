title: "icg.policy-add — Add a governance policy rule to the ICG."
namespace: oracle
domain: tools
tags: [icg, policy, add, governance, rule]
related_tools: [icg.policy-list, icg.policy-deactivate]
search_phrases:
  - "How do I add a policy rule to ICG?"
  - "Add governance policy using icg.policy-add tool"
  - "Create new policy in ICG via API"

## icg-policy-add
Adds a governance policy rule to the ICG (Infrastructure Configuration Graph).  
The tool is exposed as a **POST** endpoint at `/tools/icg.policy-add`.  
It expects a JSON payload describing the policy, which is then stored/processed by the ICG service.
The policy of record for the account rule is `service-must-use-dedicated-sa-v3` (migration 0154).  
The migration sets the two v2 policies, `service-must-use-sa-v2` and `service-must-use-dedicated-sa-v2`, to inactive.  
The saved fixtures of the policy v3 are in `config/icg-fixtures`. Run all saved fixtures with `icg.test-policy` and `fixture_name` `*`. The tool still needs `policy_id`.  
The runner reads that folder from the working directory of ukar-core.  

## icg-policy-add-parameters
- **id** (string, required) – Unique identifier for the policy.  
- **domain** (string, required) – The domain or component the policy applies to.  
- **severity** (string, required) – Severity level of the policy (e.g., “low”, “medium”, “high”).  
- **rule** (record<string, unknown>, required) – A map that describes the rule. The tool stores it as it is. The evaluator reads the key `check` to pick the rule kind.  
- **description** (string, optional) – Human‑readable description of the policy.
- **rule, kind `metadata_not_in`** – Keys: `check`, `for_type`, `field`, `forbidden_values`, `required` and `message`. The rule fails an entity when `metadata.<field>` is one of `forbidden_values`. It skips entities of other types.  
- **required** (bool, optional, default false) – With `required` true, the rule also fails an empty value: an absent key, a null, an empty string or spaces.  

## icg-policy-add-example
```bash
curl -X POST http://localhost:8080/tools/icg.policy-add \
  -H "Content-Type: application/json" \
  -d '{
        "id": "policy-123",
        "domain": "compute",
        "severity": "high",
        "rule": {
          "instance_type_allowed": ["n1-standard-1", "n2-standard-2"]
        },
        "description": "Restricts compute instance types to approved sizes"
      }'
```
*Expected response*: HTTP 200 OK (the implementation does not define a response body in the provided code).

Rule kind `metadata_not_in`, with `required`. This is the rule of the policy v3:
```json
{"id": "service-must-use-dedicated-sa-v3", "domain": "iam", "severity": "violation",
 "rule": {"check": "metadata_not_in", "for_type": "service", "field": "service_account",
          "required": true,
          "forbidden_values": ["acme-api-service@acme-api-dev.iam.gserviceaccount.com"],
          "message": "A service must use its own dedicated account."}}
```

## icg-policy-add-errors
- No explicit error responses are defined in the provided source code.  
  (Any validation or parsing failures would be handled by the surrounding framework, but specific status codes or messages are not documented.)

## icg-policy-add-antipatterns
- **Using a method other than POST** – the endpoint is registered only for `POST`; other methods will result in a 404 or method‑not‑allowed response.  
- **Omitting required fields (`id`, `domain`, `severity`, `rule`)** – the request will be rejected because the tool’s schema requires them.  
- **Sending malformed JSON or wrong data types** – the payload must be valid JSON matching the declared types; otherwise the request cannot be processed.  
- **A `metadata_not_in` rule without `required` for a key that must exist** – an absent key passes the rule. Set `required` to true to fail it.  
- **A derived service entity** – it has no `metadata.service_account` key. The policy v3 fails it until a person or a tool sets the key with `icg.entity-update`.  

// provenance: /Users/alice/Documents/DevLabs/typescript/ukar/internal/infra/httpapi/icg/handler.go, /Users/alice/Documents/DevLabs/typescript/ukar/ukar-mcp/src/tools/icg.ts