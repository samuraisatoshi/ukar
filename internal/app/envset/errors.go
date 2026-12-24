// Package envset is the application (use-case) layer over the envsnap domain.
//
// It orchestrates the EnvConfig aggregate, append-only EnvSnapshot history,
// drift detection and merge resolution into a single transport-agnostic facade.
// The HTTP layer (internal/infra/httpapi) delegates to this service instead of
// calling domain repositories directly, keeping orchestration in one place and
// the domain free of any infrastructure import (SOLID / DDD).
package envset

import "errors"

// ErrorKind classifies a service error so transport adapters can map it to a
// protocol status (e.g. HTTP code) without inspecting message text.
type ErrorKind int

const (
	// KindInternal is an unexpected failure (repo/IO/domain invariant breach).
	KindInternal ErrorKind = iota
	// KindInvalid is a malformed or missing-input fault (HTTP 400).
	KindInvalid
	// KindNotFound is a missing aggregate or snapshot (HTTP 404).
	KindNotFound
	// KindConflict is an optimistic-lock or lifecycle clash (HTTP 409).
	KindConflict
	// KindUnprocessable is a semantically-rejected request (HTTP 422).
	KindUnprocessable
)

// Error is a kinded application error. It wraps an optional underlying cause so
// callers can still errors.Is/As the original domain sentinel.
type Error struct {
	Kind ErrorKind
	Msg  string
	Err  error
}

func (e *Error) Error() string {
	if e.Err != nil && e.Msg == "" {
		return e.Err.Error()
	}
	return e.Msg
}

func (e *Error) Unwrap() error { return e.Err }

// KindOf returns the ErrorKind of err, defaulting to KindInternal when err is
// nil or is not an *Error.
func KindOf(err error) ErrorKind {
	var e *Error
	if errors.As(err, &e) {
		return e.Kind
	}
	return KindInternal
}

func invalidErr(msg string) error       { return &Error{Kind: KindInvalid, Msg: msg} }
func notFoundErr(msg string) error      { return &Error{Kind: KindNotFound, Msg: msg} }
func conflictErr(msg string) error      { return &Error{Kind: KindConflict, Msg: msg} }
func unprocessableErr(msg string) error { return &Error{Kind: KindUnprocessable, Msg: msg} }

// internalErr wraps a low-level cause as a KindInternal fault.
func internalErr(err error) error { return &Error{Kind: KindInternal, Err: err} }

// domainInvalid wraps a domain validation error as a KindInvalid fault while
// preserving the original for errors.Is/As.
func domainInvalid(err error) error { return &Error{Kind: KindInvalid, Msg: err.Error(), Err: err} }
