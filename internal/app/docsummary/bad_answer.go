package docsummary

import (
	"errors"
	"fmt"
	"strings"

	ds "github.com/samuraisatoshi/ukar/internal/domain/docsummary"
)

// shapeReasonMax is the most characters of a reason that a retry prompt holds.
const shapeReasonMax = 300

// errBadAnswer marks a model answer that the handler cannot use. Only this error gets a retry.
var errBadAnswer = errors.New("the model answer is not usable")

// badAnswerError is a model answer that the handler cannot use. It matches ds.ErrModelFailed and errBadAnswer.
// It keeps the reason apart, so that a retry prompt can hold the reason without the prefix.
type badAnswerError struct {
	prefix string
	reason string
}

// newBadAnswer builds a bad answer error. The prefix names the handler and the source.
func newBadAnswer(prefix, format string, args ...any) error {
	return &badAnswerError{prefix: prefix, reason: fmt.Sprintf(format, args...)}
}

func (e *badAnswerError) Error() string {
	return fmt.Sprintf("%s: %v: %s", e.prefix, ds.ErrModelFailed, e.reason)
}

func (e *badAnswerError) Unwrap() []error { return []error{ds.ErrModelFailed, errBadAnswer} }

// isBadAnswer says if an error is a bad model answer. A model call error and a cap error are not.
func isBadAnswer(err error) bool { return errors.Is(err, errBadAnswer) }

// badReason returns the reason of a bad answer, without the prefix. Another error gives its own text.
func badReason(err error) string {
	var bad *badAnswerError
	switch {
	case err == nil:
		return ""
	case errors.As(err, &bad):
		return bad.reason
	}
	return err.Error()
}

// cutReason joins the lines of a reason with one space and keeps at most shapeReasonMax characters.
func cutReason(reason string) string {
	r := []rune(strings.Join(strings.Fields(reason), " "))
	if len(r) > shapeReasonMax {
		r = r[:shapeReasonMax]
	}
	return strings.TrimSpace(string(r))
}

// shapeRetryNote is the text that both retry prompts add to the user text, before the JSON shape.
func shapeRetryNote(reason string) string {
	return "\n\nYour last answer was not valid.\nReason: " + cutReason(reason) + "\nAnswer again. Use the same JSON shape and no other text: "
}
