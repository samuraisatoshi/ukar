// Package pkga is a test fixture used by the GoExtractor tests.
// It defines an interface and a helper function.
package pkga

// Doer is a simple interface used to test implements-relation extraction.
type Doer interface {
	Do() string
}

// Namer is an interface embedded by ComboDoer to test interface-embed detection.
type Namer interface {
	Name() string
}

// ComboDoer embeds both Doer and Namer to test interface embedding.
type ComboDoer interface {
	Doer
	Namer
}

// Helper is a package-level function called by pkgb to test calls-relation extraction.
func Helper() string { return "help" }

// Const and Var to verify EntityKindConst / EntityKindVar extraction.
const Version = "1.0"

var DefaultName = "default"
