title: "cloudprovider.gcp-region-advisor - Recommend GCP regions by compliance, latency, and cost"
namespace: oracle
domain: tools
tags: [gcp, region, advisor, compliance, latency, cost]
related_tools: []
search_phrases:
  - "Which GCP regions have the best compliance, latency and cost for my EU workload?"
  - "Give me the top GCP regions respecting GDPR and latency limits"
  - "Show GCP regions ranked by score with a maximum cost tier of 2"
  - "Find GCP regions that meet a max latency of 50ms from Europe"

## cloudprovider-gcp-region-advisor
The tool recommends Google Cloud Platform (GCP) regions ranked by compliance (such as GDPR/EU), latency, and cost.
Filter by EU data residency, maximum latency from Europe, and maximum cost tier.
The tool returns regions sorted from highest score to lowest score, with an optional count limit.

## cloudprovider-gcp-region-advisor-parameters
| Name | Type | Required | Default | Description |
| --- | --- | --- | --- | --- |
| `euRequired` | boolean | optional | `false` | When `true`, returns only regions that meet EU (GDPR) compliance. |
| `maxLatencyMs` | integer | optional | `0` | Maximum latency from Europe in milliseconds. `0` sets no limit. |
| `maxCostTier` | integer | optional | `0` | Maximum region cost tier (1-3). `0` sets no limit. Valid range: 0 to 3. |
| `topN` | integer | optional | `5` | Maximum number of regions to return. |

When you omit a parameter, the tool uses the default value above.

## cloudprovider-gcp-region-advisor-example
### Request JSON payload
```json
{
  "euRequired": true,
  "maxLatencyMs": 80,
  "maxCostTier": 2,
  "topN": 3
}
```

### Expected response (generic format)
```json
{
  "regions": [
    { "name": "europe-west1", "score": 92 },
    { "name": "europe-west3", "score": 88 },
    { "name": "europe-north1", "score": 85 }
  ]
}
```

Note: the internal scoring logic sets the exact response fields.

## cloudprovider-gcp-region-advisor-errors
- **Schema validation**: Invalid types or bounds (such as `maxCostTier` outside 0-3 or non-integer `maxLatencyMs`) trigger a `zod` validation error (usually HTTP 400).
- **No matching regions**: When no region matches the filters, the tool returns an empty list (`regions: []`) with no error code.

## cloudprovider-gcp-region-advisor-antipatterns
- **Passing out-of-range values**: Examples are `maxCostTier: 5` or `maxLatencyMs: -10`. Validation rejects the request before scoring.
- **Setting `euRequired: false` with a very low `maxLatencyMs`**: Few non-EU regions meet strict latency limits, so results can be empty. Delete or raise the latency filter.
- **Setting `topN` above available matching regions**: The tool returns all matching regions. Do not assume fewer results means a failure.
