// Package depapp implements the deploy application use cases. It orchestrates
// the domain model (internal/domain/deploy) through the declared ports, without
// touching any infrastructure adapter.
//
// # Layering rule (DIP)
//
// This package imports ONLY github.com/samuraisatoshi/ukar/internal/domain/deploy and the Go stdlib.
// It MUST NOT import internal/infra or any concrete adapter — all repositories
// and the clock are injected at the composition root.
//
// # Time
//
// Time is never read from the system clock (time.Now is forbidden). All
// timestamps are supplied by the injected deploy.Clock.
//
// # Secret values
//
// This package NEVER emits a secret value in any output, log, or error message.
// Any EnvVar marked Secret=true is rendered as *** in all outputs and audit
// findings. Callers must enforce the same contract at the presentation layer.
package depapp
