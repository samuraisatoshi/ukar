package main

import (
	"context"
	"fmt"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
)

// deploy_env_ladder.go — composition-root resolver for CD-DEPLOY-ENV-LADDER
// (W4). The promotion corridor is data on the SCOPE workspace (Envs key
// `promotion_ladder`, e.g. acme-api "dev,prod"); absent = UKAR default
// dev→qa→staging→prod. A malformed declaration is a nominal error — the
// caller fails visibly, never silently degrades to the default.
type workspacePromotionLadder struct {
	ws workspaceFinder
}

func (r workspacePromotionLadder) LadderFor(ctx context.Context, scope string) (deploy.PromotionLadder, error) {
	w, err := r.ws.FindByID(ctx, scope)
	if err != nil {
		return nil, fmt.Errorf("promotion ladder: workspace %q lookup failed: %w", scope, err)
	}
	if w == nil {
		return deploy.DefaultPromotionLadder(), nil
	}
	return deploy.ParsePromotionLadder(w.Envs["promotion_ladder"])
}
