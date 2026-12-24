package kbapp

import "context"

// DocTextReader is the read port of the vault doc that a card links. grooming-validate uses it for the STE check
// of the doc (card CD-GROOMING-DET-STE-CHECK). The infra adapter implements it.
type DocTextReader interface {
	// ReadDocText returns the text of the doc at ref, a path relative to the vault. A doc that does not exist
	// gives found false and no error. Any other failure is an error.
	ReadDocText(ctx context.Context, ref string) (text string, found bool, err error)
}
