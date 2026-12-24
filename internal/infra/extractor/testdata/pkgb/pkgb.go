// Package pkgb is a test fixture used by the GoExtractor tests.
// It imports pkga, embeds a base struct, and implements pkga.Doer.
package pkgb

import "testmod/pkga"

// Base is a base struct embedded by Worker to test struct-embed detection.
type Base struct{}

// Worker implements pkga.Doer via pointer receiver.
// It embeds Base to produce an embeds relation.
type Worker struct {
	Base
}

// Do implements pkga.Doer. It calls pkga.Helper, producing a calls relation.
func (w *Worker) Do() string {
	return pkga.Helper()
}

// Name implements pkga.Namer so that Worker also satisfies pkga.ComboDoer
// (transitively) — not directly asserted in tests but harmless.
func (w *Worker) Name() string {
	return pkga.DefaultName
}

// Run calls w.Do, producing a calls relation Run→Worker.Do.
func Run(w *Worker) string {
	return w.Do()
}
