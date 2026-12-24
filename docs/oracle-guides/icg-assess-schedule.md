title: "icg.assess-schedule - Schedule a periodic compliance assessment for an environment"
namespace: oracle
domain: tools
tags: [icg, assess, schedule, compliance, environment]
related_tools: []
search_phrases:
  - "how to set up a recurring compliance assessment for an environment"
  - "schedule periodic ICG assessments using a tool"
  - "what API call schedules a compliance check every N minutes"

## icg-assess-schedule
The `icg.assess-schedule` tool registers a periodic compliance assessment for an environment.
It records the environment identifier and recurrence interval.
The system then triggers compliance evaluations automatically at that cadence.

## icg-assess-schedule-parameters
| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `env` | string | Yes | Identifier of the target environment for the scheduled assessment. |
| `interval_minutes` | integer (number) | Yes | Minutes between successive compliance assessments. Supply a whole number. |

## icg-assess-schedule-example
```bash
curl -X POST http://<host>/tools/icg.assess-schedule \
  -H "Content-Type: application/json" \
  -d '{
        "env": "prod-east-1",
        "interval_minutes": 60
      }'
```

**Expected response:** The source code defines no custom response payload.
Typical responses return HTTP `200` with an empty body or a generic success message.

## icg-assess-schedule-errors
The source code defines no explicit error codes or messages.
The HTTP framework returns generic errors, such as `400` for malformed JSON and `500` for internal failures.

## icg-assess-schedule-antipatterns
- **Do not omit mandatory fields.** Requests without `env` or `interval_minutes` fail with a generic `400` error.
- **Do not pass non-integer intervals.** `interval_minutes` requires an integer. Schema validation rejects floats and strings.
- **Do not set a very short interval.** The source sets no lower limit, but very low values can overload downstream processing.
