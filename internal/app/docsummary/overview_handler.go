package docsummary

import (
	"context"
	"fmt"
	"strings"

	ds "github.com/samuraisatoshi/ukar/internal/domain/docsummary"
)

// OverviewMaxTokens caps the content of an overview: its sentences and its when-to-read line.
// overviewGenTokens is the token limit of one model call.
const (
	OverviewMaxTokens = 150
	overviewGenTokens = 400
)

// OverviewHandler answers the overview type. One retry fixes a bad answer or a style violation.
// It makes 2 model calls at most.
type OverviewHandler struct {
	model ds.SummaryModel
	style ds.StyleChecker
}

var _ Handler = (*OverviewHandler)(nil)

// NewOverviewHandler needs the model and the style checker. A nil port wraps ds.ErrInvalid and names the port.
func NewOverviewHandler(model ds.SummaryModel, style ds.StyleChecker) (*OverviewHandler, error) {
	switch {
	case model == nil:
		return nil, fmt.Errorf("%w: overview handler model is nil", ds.ErrInvalid)
	case style == nil:
		return nil, fmt.Errorf("%w: overview handler style checker is nil", ds.ErrInvalid)
	}
	return &OverviewHandler{model: model, style: style}, nil
}

// ready fails for a nil handler or a zero value handler, so that no call panics.
func (h *OverviewHandler) ready() error {
	if h == nil || h.model == nil || h.style == nil {
		return fmt.Errorf("%w: overview handler is not built with NewOverviewHandler", ds.ErrInvalid)
	}
	return nil
}

// Type is the summary type that this handler answers.
func (h *OverviewHandler) Type() ds.SummaryType { return ds.TypeOverview }

// Identity names the model and the prompt version for the cache key. It fits IdentityFunc.
// An unbuilt handler names no model. Its Handle call then fails with ErrInvalid.
func (h *OverviewHandler) Identity(Request) (string, string) {
	if h.ready() != nil {
		return "", OverviewPromptVersion
	}
	return h.model.Name(), OverviewPromptVersion
}

// Handle asks the model, caps the answer and checks the style. It makes 2 model calls at most.
// A bad answer or a style violation gets one retry. Then it checks the grounding. Every error names the source.
func (h *OverviewHandler) Handle(ctx context.Context, src ds.Source, req Request) (ds.Summary, error) {
	if err := h.ready(); err != nil {
		return ds.Summary{}, overviewFail(src, "check the handler", err)
	}
	if err := ctx.Err(); err != nil {
		return ds.Summary{}, overviewFail(src, "stop before the model call", err)
	}
	if err := checkLang(req.Lang); err != nil {
		return ds.Summary{}, overviewFail(src, "check the language", err)
	}
	if err := checkSourceSize(src); err != nil {
		return ds.Summary{}, overviewFail(src, "check the size", err)
	}
	system, user := overviewPrompt(src)
	draft, retried, err := h.askShaped(ctx, src, system, user)
	if err != nil {
		return ds.Summary{}, err
	}
	draft, style, err := h.review(ctx, src, system, user, draft, retried)
	if err != nil {
		return ds.Summary{}, err
	}
	return h.build(src, draft, style)
}

// askShaped asks the model. A bad answer gets one more call with the reason, and retried is true.
// A model call error and a cap error get no retry.
func (h *OverviewHandler) askShaped(ctx context.Context, src ds.Source, system, user string) (draft overviewDraft, retried bool, err error) {
	if draft, err = h.ask(ctx, src, system, user); !isBadAnswer(err) {
		return draft, false, err
	}
	draft, err = h.ask(ctx, src, system, overviewShapeRetryPrompt(user, badReason(err)))
	return draft, true, err
}

// review checks the style of the draft. A violation gets one rewrite, if no retry was used yet.
// After a retry the draft stays and the style holds the count of violations.
func (h *OverviewHandler) review(ctx context.Context, src ds.Source, system, user string, draft overviewDraft, retried bool) (overviewDraft, ds.Style, error) {
	rep := h.style.Check(draft.text())
	if rep.OK() {
		return draft, ds.Style{OK: true}, nil
	}
	if !retried {
		var err error
		if draft, err = h.ask(ctx, src, system, overviewRetryPrompt(user, rep.Examples)); err != nil {
			return overviewDraft{}, ds.Style{}, err
		}
		if rep = h.style.Check(draft.text()); rep.OK() {
			return draft, ds.Style{OK: true}, nil
		}
	}
	return draft, ds.Style{Violations: rep.Violations}, nil
}

// ask makes one model call and returns the checked and capped answer.
func (h *OverviewHandler) ask(ctx context.Context, src ds.Source, system, user string) (overviewDraft, error) {
	req, err := newSampledRequest(h.model.Name(), system, user, overviewGenTokens)
	if err != nil {
		return overviewDraft{}, overviewFail(src, "build the model request", err)
	}
	raw, err := h.model.Generate(ctx, req)
	if err != nil {
		return overviewDraft{}, overviewFail(src, "call the model", err)
	}
	if strings.TrimSpace(raw) == "" {
		return overviewDraft{}, overviewBad(src, "the model answer is empty")
	}
	draft, err := overviewParse(src, raw)
	if err != nil {
		return overviewDraft{}, err
	}
	return overviewCap(src, draft)
}

// build checks the grounding of the final text and makes the answer. The dropped count comes from the final draft only.
func (h *OverviewHandler) build(src ds.Source, d overviewDraft, style ds.Style) (ds.Summary, error) {
	meta := ds.Meta{SourceRef: src.Ref(), SourceHash: src.Hash(), Model: h.model.Name(), PromptVersion: OverviewPromptVersion}
	sum, err := ds.NewOverview(meta, d.sentences, d.when, style, ds.CheckGrounding(d.text(), src.Text()))
	if err == nil && d.dropped > 0 {
		sum, err = sum.WithOmitted(d.dropped)
	}
	if err != nil {
		return ds.Summary{}, overviewFail(src, "build the answer", err)
	}
	return sum, nil
}

// overviewAnswer is the JSON shape that the prompt asks for.
type overviewAnswer struct {
	Sentences  []string `json:"sentences"`
	WhenToRead string   `json:"when_to_read"`
}

// overviewDraft is a checked model answer: the kept sentences, the when-to-read line and the count that the cap dropped.
type overviewDraft struct {
	sentences []string
	when      string
	dropped   int
}

// text joins the kept sentences, each with a final period, and the when-to-read line with spaces.
func (d overviewDraft) text() string {
	parts := make([]string, 0, len(d.sentences)+1)
	for _, s := range d.sentences {
		parts = append(parts, overviewTerminate(s))
	}
	return strings.Join(append(parts, d.when), " ")
}

func overviewTerminate(s string) string {
	if s == "" || strings.ContainsRune(".!?", rune(s[len(s)-1])) {
		return s
	}
	return s + "."
}

// overviewParse reads the answer and checks the count and the content of the sentences. A fault is a bad answer.
func overviewParse(src ds.Source, raw string) (overviewDraft, error) {
	var a overviewAnswer
	if err := decodeStrict(raw, &a); err != nil {
		return overviewDraft{}, overviewBad(src, "%v", err)
	}
	if n := len(a.Sentences); n < ds.MinOverviewSentences || n > ds.MaxOverviewSentences {
		return overviewDraft{}, overviewBad(src, "the answer has %d sentences, an overview needs %d to %d", n, ds.MinOverviewSentences, ds.MaxOverviewSentences)
	}
	kept := make([]string, len(a.Sentences))
	for i, s := range a.Sentences {
		if kept[i] = strings.TrimSpace(s); kept[i] == "" {
			return overviewDraft{}, overviewBad(src, "sentence %d of the answer is empty", i+1)
		}
	}
	when := strings.TrimSpace(a.WhenToRead)
	if when == "" {
		return overviewDraft{}, overviewBad(src, "the when_to_read line of the answer is empty")
	}
	return overviewDraft{sentences: kept, when: when}, nil
}

// overviewCap drops the last sentences while the content is over the cap. It keeps at least the minimum.
// A draft that is still over the cap with the minimum is an error. The source causes it, so it is no bad answer.
func overviewCap(src ds.Source, d overviewDraft) (overviewDraft, error) {
	for overviewTokens(d) > OverviewMaxTokens && len(d.sentences) > ds.MinOverviewSentences {
		d.sentences = d.sentences[:len(d.sentences)-1]
		d.dropped++
	}
	if n := overviewTokens(d); n > OverviewMaxTokens {
		cause := fmt.Errorf("%w: the content has %d tokens with %d sentences, the cap is %d tokens", ds.ErrModelFailed, n, len(d.sentences), OverviewMaxTokens)
		return overviewDraft{}, overviewFail(src, "cap the answer", cause)
	}
	return d, nil
}

func overviewTokens(d overviewDraft) int { return tokensOf([]byte(d.text())) }

// overviewFail adds the source ref and the step to an error. It keeps the cause for errors.Is.
func overviewFail(src ds.Source, step string, err error) error {
	return fmt.Errorf("docsummary: overview of %s: %s: %w", src.Ref(), step, err)
}

// overviewBad is an error for a model answer that cannot be used. It wraps ds.ErrModelFailed and errBadAnswer, not ds.ErrInvalid.
func overviewBad(src ds.Source, format string, args ...any) error {
	return newBadAnswer("docsummary: overview of "+src.Ref(), format, args...)
}
