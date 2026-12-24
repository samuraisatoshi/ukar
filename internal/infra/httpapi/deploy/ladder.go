package deployhttp

// ladder.go — CD-DEPLOY-ENV-LADDER (W4). The promotion corridor is data per
// workspace (workspace Envs `promotion_ladder`, e.g. acme-api "dev,prod");
// absent = the UKAR default corridor. Consumed by manifest-target-set
// (enforcement) and the preflight parity check (peer scoping).

import (
	"context"
	"net/http"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

// PromotionLadderResolver resolves the active promotion corridor of a
// governance scope. A resolution/parse error must surface — callers fail
// nominally, never fall back silently.
type PromotionLadderResolver interface {
	LadderFor(ctx context.Context, scope string) (deploy.PromotionLadder, error)
}

// activeLadder resolves the request scope's corridor. nil resolver = default
// corridor (pre-W4 behaviour preserved).
func (h *DeployHandlers) activeLadder(r *http.Request) (deploy.PromotionLadder, error) {
	if h.d.Ladder == nil {
		return deploy.DefaultPromotionLadder(), nil
	}
	_, scope := h.requestorAndScope(r)
	return h.d.Ladder.LadderFor(r.Context(), scope)
}
