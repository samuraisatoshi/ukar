// Package iacapp implements the infrastructure-as-code (iac) application use
// cases: configuration matrix and parity checks, domain lifecycle (init/list/get),
// plan diffing, and dependency-order computation.
//
// It orchestrates the domain model in github.com/samuraisatoshi/ukar/internal/domain/iac through
// the declared ports, without touching infrastructure adapters.
//
// Layering rule (DIP): this package imports ONLY github.com/samuraisatoshi/ukar/internal/domain/iac
// and the Go standard library. It MUST NOT import internal/infra or any
// concrete adapter — repositories and the clock are injected at the composition
// root via the Ports structs. Time is obtained exclusively through the
// iac.Clock port; time.Now is never called.
package iacapp
