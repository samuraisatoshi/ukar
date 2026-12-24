package depapp

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

// AccountOp is the op of an account change on the patch tool.
type AccountOp string

const (
	// OpSetServiceAccount leaves exactly one account.
	OpSetServiceAccount AccountOp = "set-sa"
	// OpRemoveServiceAccount removes each copy of one account.
	OpRemoveServiceAccount AccountOp = "remove-sa"
)

// ErrUnknownAccountOp is returned for an op that is not set-sa or remove-sa.
var ErrUnknownAccountOp = errors.New("depapp: unknown account op")

// AccountResult is the answer of ChangeServiceAccount: the manifest as stored
// after the call (the unchanged manifest on a dry run or a no-op) and the change.
type AccountResult struct {
	Manifest deploy.Manifest
	Change   deploy.AccountChange
}

// ChangeServiceAccount applies set-sa or remove-sa to the stored manifest. On a
// dry run, or when the change changes nothing, it writes nothing.
//
// It does not use rebuild: the stored manifest is copied, only the account list
// is replaced, and the copy is validated and saved. So no other field can change
// (rebuild does not carry RuntimeName, for example). Spec:
// 11-Domain-Reference/CD-DEPLOY-MANIFEST-SET-SA-spec.
func (s *ManifestService) ChangeServiceAccount(ctx context.Context, service string, env deploy.Env, op AccountOp, sa string, dryRun bool) (AccountResult, error) {
	m, err := s.ports.Manifests.GetManifest(ctx, service, env)
	if err != nil {
		return AccountResult{}, err
	}
	ch, err := accountChange(op, m.ServiceAccounts, sa)
	if err != nil {
		return AccountResult{}, err
	}
	if dryRun || !ch.Changed() {
		return AccountResult{Manifest: m, Change: ch}, nil
	}
	m.ServiceAccounts = append([]string{}, ch.After...)
	if problems := m.Validate(); len(problems) > 0 {
		return AccountResult{}, fmt.Errorf("depapp: manifest %q env %q: %w: %s",
			m.Service, string(m.Env), deploy.ErrManifestInvalid, strings.Join(problems, "; "))
	}
	if err := s.ports.Manifests.SaveManifest(ctx, m); err != nil {
		return AccountResult{}, err
	}
	return AccountResult{Manifest: m, Change: ch}, nil
}

func accountChange(op AccountOp, current []string, sa string) (deploy.AccountChange, error) {
	switch op {
	case OpSetServiceAccount:
		return deploy.SetServiceAccount(current, sa)
	case OpRemoveServiceAccount:
		return deploy.RemoveServiceAccount(current, sa)
	default:
		return deploy.AccountChange{}, fmt.Errorf("%w: %q", ErrUnknownAccountOp, string(op))
	}
}
