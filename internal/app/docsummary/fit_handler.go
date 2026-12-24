package docsummary

import (
	"context"
	"fmt"
	"strings"

	ds "github.com/samuraisatoshi/ukar/internal/domain/docsummary"
)

// FitMaxTokens caps the content of a fit answer: the refs of its ranges, joined with one space.
// fitGenTokens is the token limit of the model call.
const (
	FitMaxTokens = 150
	fitGenTokens = 200
)

// FitHandler answers the fit type. Its parser is strict, but it repairs two safe cases. One retry fixes a bad answer.
// It makes 2 model calls at most.
type FitHandler struct {
	model ds.SummaryModel
}

var _ Handler = (*FitHandler)(nil)

// NewFitHandler needs the model. A nil model wraps ds.ErrInvalid.
func NewFitHandler(model ds.SummaryModel) (*FitHandler, error) {
	if model == nil {
		return nil, fmt.Errorf("%w: fit handler model is nil", ds.ErrInvalid)
	}
	return &FitHandler{model: model}, nil
}

// ready fails for a nil handler or a zero value handler, so that no call panics.
func (h *FitHandler) ready() error {
	if h == nil || h.model == nil {
		return fmt.Errorf("%w: fit handler is not built with NewFitHandler", ds.ErrInvalid)
	}
	return nil
}

// Type is the summary type that this handler answers.
func (h *FitHandler) Type() ds.SummaryType { return ds.TypeFit }

// Identity names the model and the prompt version for the cache key. It fits IdentityFunc.
// An unbuilt handler names no model. Its Handle call then fails with ErrInvalid.
func (h *FitHandler) Identity(Request) (string, string) {
	if h.ready() != nil {
		return "", FitPromptVersion
	}
	return h.model.Name(), FitPromptVersion
}

// Handle asks the model if the document fits the need, parses the answer and caps the ranges.
// A bad answer gets one retry. After that it is an error and never a verdict. Every error names the source.
func (h *FitHandler) Handle(ctx context.Context, src ds.Source, req Request) (ds.Summary, error) {
	if err := h.ready(); err != nil {
		return ds.Summary{}, fitFail(src, "check the handler", err)
	}
	if err := ctx.Err(); err != nil {
		return ds.Summary{}, fitFail(src, "stop before the model call", err)
	}
	if err := checkLang(req.Lang); err != nil {
		return ds.Summary{}, fitFail(src, "check the language", err)
	}
	if err := checkSourceSize(src); err != nil {
		return ds.Summary{}, fitFail(src, "check the size", err)
	}
	need, err := ds.NewNeed(req.Need)
	if err != nil {
		return ds.Summary{}, fitFail(src, "check the need", err)
	}
	verdict, reads, err := h.answer(ctx, src, need)
	if err != nil {
		return ds.Summary{}, err
	}
	reads, dropped, err := fitCap(src, reads)
	if err != nil {
		return ds.Summary{}, err
	}
	return h.build(src, need, verdict, reads, dropped)
}

// answer asks the model and parses the answer. A bad answer gets one more call with the reason.
// A model call error gets no retry.
func (h *FitHandler) answer(ctx context.Context, src ds.Source, need ds.Need) (ds.Verdict, []ds.Range, error) {
	system, user := fitPrompt(src, need)
	verdict, reads, err := h.askParse(ctx, src, system, user)
	if !isBadAnswer(err) {
		return verdict, reads, err
	}
	return h.askParse(ctx, src, system, fitShapeRetryPrompt(user, badReason(err)))
}

// askParse makes one model call and parses the answer. The parser repairs two safe cases only.
func (h *FitHandler) askParse(ctx context.Context, src ds.Source, system, user string) (ds.Verdict, []ds.Range, error) {
	raw, err := h.ask(ctx, src, system, user)
	if err != nil {
		return "", nil, err
	}
	return fitParse(src, raw)
}

// ask makes one model call and returns the raw answer. An empty answer is a bad answer.
func (h *FitHandler) ask(ctx context.Context, src ds.Source, system, user string) (string, error) {
	req, err := newSampledRequest(h.model.Name(), system, user, fitGenTokens)
	if err != nil {
		return "", fitFail(src, "build the model request", err)
	}
	raw, err := h.model.Generate(ctx, req)
	if err != nil {
		return "", fitFail(src, "call the model", err)
	}
	if strings.TrimSpace(raw) == "" {
		return "", fitBad(src, "the model answer is empty")
	}
	return raw, nil
}

// build makes the answer. The model gives no free text, so the style and the grounding are ok.
func (h *FitHandler) build(src ds.Source, need ds.Need, verdict ds.Verdict, reads []ds.Range, dropped int) (ds.Summary, error) {
	meta := ds.Meta{SourceRef: src.Ref(), SourceHash: src.Hash(), Model: h.model.Name(), PromptVersion: FitPromptVersion}
	sum, err := ds.NewFit(meta, need, verdict, reads, ds.Style{OK: true}, ds.Grounding{OK: true, Missing: []string{}})
	if err == nil && dropped > 0 {
		sum, err = sum.WithOmitted(dropped)
	}
	if err != nil {
		return ds.Summary{}, fitFail(src, "build the answer", err)
	}
	return sum, nil
}

// fitRange and fitAnswer are the JSON shape that the prompt asks for.
type fitRange struct {
	Start int `json:"start"`
	End   int `json:"end"`
}

type fitAnswer struct {
	Verdict string     `json:"verdict"`
	Ranges  []fitRange `json:"ranges"`
}

// fitParse reads the answer. A no drops its ranges, and a range that ends past the last line is cut.
// Any other fault is a bad answer and never a verdict. A domain error goes in with %v, so it is not ds.ErrInvalid.
func fitParse(src ds.Source, raw string) (ds.Verdict, []ds.Range, error) {
	var a fitAnswer
	if err := decodeStrict(raw, &a); err != nil {
		return "", nil, fitBad(src, "%v", err)
	}
	verdict, err := ds.ParseVerdict(a.Verdict)
	if err != nil {
		return "", nil, fitBad(src, "the verdict %q is not one of yes, partial, no", a.Verdict)
	}
	if verdict == ds.VerdictNo {
		return verdict, []ds.Range{}, nil
	}
	reads, err := fitRanges(src, a.Ranges)
	if err != nil {
		return "", nil, err
	}
	if len(reads) == 0 {
		return "", nil, fitBad(src, "the verdict is %s and the answer names no range", verdict)
	}
	return verdict, reads, nil
}

// fitRanges makes the domain ranges. A range that starts inside the document and ends past the last line ends at the last line.
// A range that starts after the last line, or that the domain refuses, is a bad answer.
func fitRanges(src ds.Source, named []fitRange) ([]ds.Range, error) {
	lines := src.Lines()
	reads := make([]ds.Range, 0, len(named))
	for i, r := range named {
		end := r.End
		if r.Start <= lines && end > lines {
			end = lines
		}
		rng, err := ds.NewRange(r.Start, end)
		if err != nil {
			return nil, fitBad(src, "range %d of the answer is %d-%d: %v", i+1, r.Start, r.End, err)
		}
		if r.Start > lines {
			return nil, fitBad(src, "range %d of the answer is %d-%d, the document has %d lines", i+1, r.Start, r.End, lines)
		}
		reads = append(reads, rng)
	}
	return reads, nil
}

// fitCap drops the last ranges while the refs are over the cap, and counts them. It keeps one range at least.
// A range that is over the cap alone is an error: nothing is cut inside a ref. It is no bad answer.
func fitCap(src ds.Source, reads []ds.Range) ([]ds.Range, int, error) {
	dropped := 0
	for fitTokens(src, reads) > FitMaxTokens && len(reads) > 1 {
		reads = reads[:len(reads)-1]
		dropped++
	}
	if n := fitTokens(src, reads); n > FitMaxTokens {
		return nil, 0, fitFail(src, "cap the answer", fmt.Errorf("%w: the ref of one range has %d tokens, the cap is %d tokens", ds.ErrInvalid, n, FitMaxTokens))
	}
	return reads, dropped, nil
}

// fitTokens measures the content of the answer: the refs of the ranges, joined with one space.
func fitTokens(src ds.Source, reads []ds.Range) int {
	refs := make([]string, len(reads))
	for i, r := range reads {
		refs[i] = r.RefIn(src.Ref())
	}
	return tokensOf([]byte(strings.Join(refs, " ")))
}

// fitFail adds the source ref and the step to an error. It keeps the cause for errors.Is.
func fitFail(src ds.Source, step string, err error) error {
	return fmt.Errorf("docsummary: fit of %s: %s: %w", src.Ref(), step, err)
}

// fitBad is an error for a model answer that cannot be used. It wraps ds.ErrModelFailed and errBadAnswer, not ds.ErrInvalid.
func fitBad(src ds.Source, format string, args ...any) error {
	return newBadAnswer("docsummary: fit of "+src.Ref(), format, args...)
}
