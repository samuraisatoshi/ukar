package wshttp

import "github.com/samuraisatoshi/ukar/internal/domain/workspace"

// parseCardPolicyField reads the optional card_policy of workspace.update (EP-GROOMING-DETERMINISM).
// An absent field (nil) gives nil and no error: the call changes nothing about the policy.
// A present field must be the exact string v1 or v2. The empty string is present, so it is an error.
func parseCardPolicyField(raw *string) (*workspace.CardPolicy, error) {
	if raw == nil {
		return nil, nil
	}
	p, err := workspace.ParseCardPolicy(*raw)
	if err != nil {
		return nil, err
	}
	return &p, nil
}
