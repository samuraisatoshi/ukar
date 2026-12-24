title: "cloudprovider.infra-region-advisor - Multi-cloud region recommendation with EU compliance, latency, and cost filters"
namespace: oracle
domain: tools
tags: [cloud, region, recommendation, gcp, aws, azure, eu, latency, cost]
related_tools: []
search_phrases:
  - "Which cloud regions comply with EU regulations and have low latency?"
  - "Show me the top 5 regions across GCP, AWS, and Azure with cost tier up to 2"
  - "Recommend regions preferring Azure and limiting latency to 80 ms from Europe"

## cloudprovider-infra-region-advisor
Evaluates cloud regions across GCP, AWS, and Azure and returns a ranked recommendation list.
Ranking uses three criteria: EU compliance, network latency from Europe, and provider cost tier.
You can filter by EU compliance, maximum latency (ms), and cost tier (1-3).
You can also boost one provider score and limit the number of returned regions.

## cloudprovider-infra-region-advisor-parameters
| Parameter | Type | Required | Default | Description |
| --- | --- | --- | --- | --- |
| `euRequired` | boolean | optional | `false` | When `true`, returns only EU-compliant regions. |
| `maxLatencyMs` | integer (number) | optional | `0` | Maximum latency from Europe in milliseconds. `0` disables this filter. |
| `maxCostTier` | integer (0-3) | optional | `0` | Maximum cost tier (1-3). `0` disables this filter. |
| `preferProvider` | enum: `"gcp"`, `"aws"`, `"azure"`, `""` | optional | `""` | Provider whose regions receive a score boost. `""` applies no boost. |
| `topN` | integer (number) | optional | `10` | Maximum number of regions to return. |

When you omit a parameter, the tool uses the default value above.

## cloudprovider-infra-region-advisor-example
### Request (JSON payload)
```json
{
  "euRequired": true,
  "maxLatencyMs": 100,
  "maxCostTier": 2,
  "preferProvider": "aws",
  "topN": 5
}
```

### Typical response
```json
[
  {"region":"eu-west-1","provider":"aws","score":95},
  {"region":"europe-west2","provider":"gcp","score":92},
  {"region":"francecentral","provider":"azure","score":89},
  {"region":"europe-north1","provider":"gcp","score":85},
  {"region":"eu-central-1","provider":"aws","score":83}
]
```
The implementation sets the exact fields in each object.
The response is a JSON array with up to `topN` regions ordered by score.

## cloudprovider-infra-region-advisor-errors
| Condition | HTTP Status | Message |
| --- | --- | --- |
| Parameter type mismatch (for example, string for `maxLatencyMs`) | 400 | Zod schema validation error showing the expected type. |
| `maxCostTier` outside 0-3 | 400 | `"maxCostTier must be between 0 and 3"` (from Zod). |
| `preferProvider` outside enum values | 400 | `"preferProvider must be one of [gcp, aws, azure, ]"` (from Zod). |
| Unexpected failure in the recommendation engine | 500 | `"Internal server error"`. |

## cloudprovider-infra-region-advisor-antipatterns
- **Passing negative numbers** for `maxLatencyMs` or `topN`: Schema validation expects non-negative integers and returns an error.
- **Setting `maxCostTier` to `0` with `euRequired: true` expecting cost filtering**: Zero disables cost-tier filtering and allows regions above your budget.
- **Leaving `preferProvider` empty when prioritizing one cloud**: An empty string applies no boost, so scoring uses only the other criteria.
- **Setting a very high `topN` (for example, `1000`)**: High limits increase processing time and memory use and can trigger timeouts. Keep `topN` reasonable (for example, 100 or less).
