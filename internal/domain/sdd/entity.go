package sdd

// SDDDocument is the core value object for Spec-Driven Development scaffolding.
// All fields are plain strings so the domain has zero infrastructure imports.
type SDDDocument struct {
	Title      string // human-readable name of the domain/feature
	Components string // component descriptions, one per line
	Interfaces string // interface/port definitions, one per line
	DataModels string // data model descriptions, one per line
}
