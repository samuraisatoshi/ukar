package workspace

import (
	"context"
	"errors"
	"fmt"
)

// ErrInvalidCardPolicy is returned for a card policy value that is not v1 and not v2. The HTTP layer maps it to 400.
var ErrInvalidCardPolicy = errors.New("invalid card policy")

// CardPolicy is the version of the card rules that a workspace follows (EP-GROOMING-DETERMINISM).
// A workspace that runs in the previous format keeps v1 and keeps working: the new rules apply only under v2.
type CardPolicy string

const (
	// CardPolicyV1 is the previous behavior. It is the policy of every workspace that has no valid v2 setting.
	CardPolicyV1 CardPolicy = "v1"
	// CardPolicyV2 is the new behavior of the epic EP-GROOMING-DETERMINISM.
	CardPolicyV2 CardPolicy = "v2"
)

// MetadataKeyCardPolicy is the key of the setting in Workspace.Metadata.
const MetadataKeyCardPolicy = "card_policy"

// CardPolicyOf returns the card policy of a workspace. It returns v2 only when the stored value is the exact string
// v2. A missing key, an empty value, a value that is not a string, and any other string give v1, the safe value.
func CardPolicyOf(w *Workspace) CardPolicy {
	if w == nil {
		return CardPolicyV1
	}
	if v, ok := w.Metadata[MetadataKeyCardPolicy].(string); ok && v == string(CardPolicyV2) {
		return CardPolicyV2
	}
	return CardPolicyV1
}

// CardPolicySource gives the card policy of a workspace by its id.
type CardPolicySource func(ctx context.Context, workspaceID string) CardPolicy

// Of returns the policy of the workspace. A nil source gives v1: code with no source keeps the previous behavior.
// Any answer other than v2 is v1.
func (f CardPolicySource) Of(ctx context.Context, workspaceID string) CardPolicy {
	if f == nil || f(ctx, workspaceID) != CardPolicyV2 {
		return CardPolicyV1
	}
	return CardPolicyV2
}

// ParseCardPolicy turns a string into a card policy. Only the exact strings v1 and v2 are allowed.
// Any other string, the empty string too, is an error that names the allowed values.
func ParseCardPolicy(s string) (CardPolicy, error) {
	switch p := CardPolicy(s); p {
	case CardPolicyV1, CardPolicyV2:
		return p, nil
	}
	return "", fmt.Errorf("%w: card_policy %q is not allowed: use %q or %q", ErrInvalidCardPolicy, s, string(CardPolicyV1), string(CardPolicyV2))
}

// SetCardPolicy stores the card policy in the metadata. Only v1 and v2 are allowed. Any other value is an error,
// and the metadata is not changed.
func (w *Workspace) SetCardPolicy(p CardPolicy) error {
	if _, err := ParseCardPolicy(string(p)); err != nil {
		return err
	}
	if w.Metadata == nil {
		w.Metadata = make(map[string]interface{})
	}
	w.Metadata[MetadataKeyCardPolicy] = string(p)
	w.touch()
	return nil
}
