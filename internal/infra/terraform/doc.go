// Package terraform implements the iac.Inspector port by shelling out to the
// terraform binary (terraform show -json). No cloud SDK is used — pure Go,
// CGO_ENABLED=0.
//
// Fail-fast rule: if the terraform binary is absent from PATH, or if the cloud
// provider rejects the request due to missing or invalid credentials, Observe
// returns an error wrapping iac.ErrInspectorUnavailable immediately. The
// adapter never fabricates observed state, and it never falls back to a mock
// response.
//
// Security rule: no credential, token, or secret value is ever included in
// error messages or log output. When a command fails with a
// credential/permission error, the adapter replaces the raw stderr text with a
// generic message that confirms the failure category without echoing any
// sensitive value.
//
// The runner and lookPath seams are injectable so the adapter can be tested
// without a real terraform binary or network connection.
package terraform
