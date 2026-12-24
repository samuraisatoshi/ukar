// Package docsummary is the application layer of doc_summarize. It imports the standard library and the domain only.
package docsummary

import (
	"context"
	"errors"
	"fmt"
	"strings"

	ds "github.com/samuraisatoshi/ukar/internal/domain/docsummary"
)

// ErrUnsupportedType means that no handler is registered for the requested summary type.
var ErrUnsupportedType = errors.New("docsummary: no handler for the summary type")

// Request is one call of doc_summarize. Lang and ModelRole are empty for the defaults.
type Request struct {
	Target    string
	Type      ds.SummaryType
	Need      string
	Lang      string
	ModelRole string
}

// Validate checks the request before any read. A fit request needs a need.
func (r Request) Validate() error {
	if strings.TrimSpace(r.Target) == "" {
		return fmt.Errorf("%w: target is empty", ds.ErrInvalid)
	}
	if _, err := ds.ParseSummaryType(string(r.Type)); err != nil {
		return err
	}
	if r.Type == ds.TypeFit {
		if _, err := ds.NewNeed(r.Need); err != nil {
			return err
		}
	}
	return nil
}

// Handler answers one summary type. A new type is a new Handler: the Service does not change.
type Handler interface {
	Type() ds.SummaryType
	Handle(ctx context.Context, src ds.Source, req Request) (ds.Summary, error)
}

// Summarizer is the use case that the HTTP adapter calls.
type Summarizer interface {
	Summarize(ctx context.Context, req Request) (ds.Summary, error)
}

// Service reads the source and hands it to the handler of the requested type.
type Service struct {
	reader   ds.SourceReader
	handlers map[ds.SummaryType]Handler
}

var _ Summarizer = (*Service)(nil)

// NewService needs a reader and at least one handler, and no two handlers for the same type.
func NewService(reader ds.SourceReader, handlers ...Handler) (*Service, error) {
	if reader == nil {
		return nil, fmt.Errorf("%w: source reader is nil", ds.ErrInvalid)
	}
	if len(handlers) == 0 {
		return nil, fmt.Errorf("%w: no handler", ds.ErrInvalid)
	}
	byType := make(map[ds.SummaryType]Handler, len(handlers))
	for i, h := range handlers {
		if h == nil {
			return nil, fmt.Errorf("%w: handler %d is nil", ds.ErrInvalid, i+1)
		}
		if _, dup := byType[h.Type()]; dup {
			return nil, fmt.Errorf("%w: two handlers for type %q", ds.ErrInvalid, h.Type())
		}
		byType[h.Type()] = h
	}
	return &Service{reader: reader, handlers: byType}, nil
}

// Summarize validates the request, finds the handler, reads the source and returns the handler answer.
// An unknown type fails before the read. Every error names the target or the source.
func (s *Service) Summarize(ctx context.Context, req Request) (ds.Summary, error) {
	if err := req.Validate(); err != nil {
		return ds.Summary{}, err
	}
	h, ok := s.handlers[req.Type]
	if !ok {
		return ds.Summary{}, fmt.Errorf("%w: %q", ErrUnsupportedType, req.Type)
	}
	src, err := s.reader.Read(ctx, req.Target)
	if err != nil {
		return ds.Summary{}, fmt.Errorf("docsummary: read %q: %w", req.Target, err)
	}
	sum, err := h.Handle(ctx, src, req)
	if err != nil {
		return ds.Summary{}, fmt.Errorf("docsummary: %s of %s: %w", req.Type, src.Ref(), err)
	}
	return sum, nil
}
