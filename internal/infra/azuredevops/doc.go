// Package azuredevops provides a minimal REST client for the Azure DevOps
// REST API (v7.0). HTTP-only — no SDK, no CGO. An injectable Doer interface
// (satisfied by *http.Client) enables unit tests without network access.
//
// # Security (org guardrails)
//
// The Personal Access Token (PAT) is read exclusively from the
// AZURE_DEVOPS_PAT environment variable at construction time. It is:
//   - NEVER logged or returned in clear text.
//   - NEVER stored beyond the struct lifetime.
//   - Masked as *** in all error messages via maskPAT.
//   - Used only to build the Authorization header inline per request; the
//     header value is not stored after the request completes.
package azuredevops
