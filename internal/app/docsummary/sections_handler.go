package docsummary

import (
	"context"
	"errors"
	"fmt"

	ds "github.com/samuraisatoshi/ukar/internal/domain/docsummary"
)

// ErrUnsupportedKind means that no extractor supports the kind of the source.
var ErrUnsupportedKind = errors.New("docsummary: no section extractor for the source kind")

// SectionsHandler answers the sections type. It holds no model: the answer is deterministic.
type SectionsHandler struct {
	extractors []ds.SectionExtractor
}

var _ Handler = (*SectionsHandler)(nil)

// NewSectionsHandler takes the extractors in order of preference: the first one that supports a kind wins.
func NewSectionsHandler(extractors ...ds.SectionExtractor) (*SectionsHandler, error) {
	if len(extractors) == 0 {
		return nil, fmt.Errorf("%w: no section extractor", ds.ErrInvalid)
	}
	for i, e := range extractors {
		if e == nil {
			return nil, fmt.Errorf("%w: section extractor %d is nil", ds.ErrInvalid, i+1)
		}
	}
	return &SectionsHandler{extractors: append([]ds.SectionExtractor(nil), extractors...)}, nil
}

// Type is the summary type that this handler answers.
func (h *SectionsHandler) Type() ds.SummaryType { return ds.TypeSections }

// Handle extracts the sections, checks that each range is inside the source, and caps the answer.
// A kind with no extractor, an extractor failure and a range outside the source are errors.
func (h *SectionsHandler) Handle(ctx context.Context, src ds.Source, _ Request) (ds.Summary, error) {
	if err := ctx.Err(); err != nil {
		return ds.Summary{}, err
	}
	ext := h.pick(src.Kind())
	if ext == nil {
		return ds.Summary{}, fmt.Errorf("%w: %s has the kind %q", ErrUnsupportedKind, src.Ref(), src.Kind())
	}
	secs, err := ext.Extract(src.Text())
	if err != nil {
		return ds.Summary{}, fmt.Errorf("extract the sections of %s: %w", src.Ref(), err)
	}
	for _, s := range secs {
		if end := s.Range().End(); end > src.Lines() {
			return ds.Summary{}, fmt.Errorf("%w: section %q of %s ends at line %d, the source has %d", ds.ErrInvalid, s.Title(), src.Ref(), end, src.Lines())
		}
	}
	return capSections(ds.Meta{SourceRef: src.Ref(), SourceHash: src.Hash()}, secs)
}

func (h *SectionsHandler) pick(kind ds.SourceKind) ds.SectionExtractor {
	for _, e := range h.extractors {
		if e.Supports(kind) {
			return e
		}
	}
	return nil
}
