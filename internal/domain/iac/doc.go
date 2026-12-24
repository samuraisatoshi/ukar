// Package iac defines the domain model for the infrastructure-as-code bounded
// context: IaC domains, resources, configuration matrices, drift reports, and
// deployment plans.
//
// Layering rule: this package is stdlib-only and MUST NOT import internal/infra
// or internal/app. Ports (interfaces) are declared here; implementations live
// in the infra/app layers and are wired at the composition root. The domain
// never reads the system clock directly — timestamps are supplied by the
// application layer through the Clock port.
package iac
