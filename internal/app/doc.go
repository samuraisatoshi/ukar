// Package app contains use cases and the composition root.
//
// The composition root is the single place allowed to depend on both the
// domain (ports) and the infra (adapters), wiring concrete implementations
// to the interfaces the domain declares.
package app
