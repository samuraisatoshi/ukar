package mcphttp

import (
	"context"
	"log/slog"
	"os"

	"github.com/samuraisatoshi/ukar/internal/app/artifact"
	"github.com/samuraisatoshi/ukar/internal/app/ref"
	domainpolicy "github.com/samuraisatoshi/ukar/internal/domain/mcppolicy"
)

// ArtifactRefPutter stores capped tool outputs in the process-wide artifact store.
type ArtifactRefPutter struct {
	store *artifact.Store
}

// NewArtifactRefPutter adapts store to domainpolicy.RefPutter.
func NewArtifactRefPutter(store *artifact.Store) *ArtifactRefPutter {
	return &ArtifactRefPutter{store: store}
}

// Put writes text to store under workspaceID and returns the ref URI.
func (p *ArtifactRefPutter) Put(ctx context.Context, workspaceID, kind, text string) (string, error) {
	if p == nil || p.store == nil {
		return "", nil
	}
	return p.store.Put(ctx, ref.Scope{WorkspaceID: workspaceID, WorkspaceOnly: true}, kind, text)
}

// ProfileFromEnv reads UKAR_TOOL_PROFILE and UKAR_TOOL_POLICY, falling back to legacy on invalid values.
func ProfileFromEnv(logger *slog.Logger) domainpolicy.ProfileSetting {
	setting, err := domainpolicy.ParseProfile(os.Getenv("UKAR_TOOL_PROFILE"), os.Getenv("UKAR_TOOL_POLICY"))
	if err != nil {
		if logger != nil {
			logger.Warn("invalid tool policy setting; falling back to legacy", "err", err.Error())
		}
		return domainpolicy.SettingLegacy
	}
	return setting
}
