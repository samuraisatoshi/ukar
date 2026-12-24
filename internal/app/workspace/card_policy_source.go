package workspace

import (
	"context"
	"errors"
	"log/slog"

	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

// CardPolicySourceFor gives the card policy of a workspace (EP-GROOMING-DETERMINISM). It reads the workspace
// record on each call, so a change of the policy by the owner applies at once, with no restart.
// The answer is v1 when the workspace is unknown. A read error also gives v1, the safe value, and is logged:
// a database fault must not move a workspace to the new rules, and it must not pass in silence.
func CardPolicySourceFor(repo workspace.WorkspaceRepository) workspace.CardPolicySource {
	return func(ctx context.Context, workspaceID string) workspace.CardPolicy {
		if repo == nil || workspaceID == "" {
			return workspace.CardPolicyV1
		}
		w, err := repo.FindByID(ctx, workspaceID)
		switch {
		case err == nil:
			return workspace.CardPolicyOf(w)
		case errors.Is(err, workspace.ErrNotFound):
			return workspace.CardPolicyV1
		default:
			slog.WarnContext(ctx, "card policy: the workspace read failed, v1 applies", "workspace_id", workspaceID, "err", err)
			return workspace.CardPolicyV1
		}
	}
}

// CardPolicyV2Check returns a check for one workspace. It is true only when the workspace is on policy v2.
func CardPolicyV2Check(src workspace.CardPolicySource, workspaceID string) func(context.Context) bool {
	return func(ctx context.Context) bool { return src.Of(ctx, workspaceID) == workspace.CardPolicyV2 }
}
