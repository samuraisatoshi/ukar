// Package cloud implements the deploy.Reconciler port for Google Cloud
// infrastructure. HTTP-only, no CGO, no SDK. This is a fail-fast adapter:
// cloud apply is deferred to a future wave; every call performs binary and
// credential pre-flight then returns deploy.ErrReconcilerUnavailable until
// the full implementation lands.
//
// # Security
//
// Secret EnvVar values from deploy.Manifest (EnvVar.Secret == true) are NEVER
// logged or included in error messages. Any function that handles a Manifest
// must guard against accidental emission of secret fields.
package cloud
