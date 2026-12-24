package kbhttp

import (
	"context"
	"encoding/json"
	"net/http"

	kbapp "github.com/samuraisatoshi/ukar/internal/app/kanban"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// vaultPortFor returns a VaultRAGPort scoped to the effective workspace (EP-080).
// Factory takes priority so vault searches hit the correct workspace×namespace partition.
func (h *KanbanIntelHandlers) vaultPortFor(r *http.Request) kbapp.VaultRAGPort {
	if h.d.VaultRAGPortFactory != nil { return h.d.VaultRAGPortFactory(h.effectiveWS(r)) }
	return h.d.VaultRAGPort
}

// persistGroomingProfile serialises complexity_profile + ac_completeness to
// card metadata under GroomingProfileMetaKey. Errors are silently ignored:
// persistence is best-effort and must not fail the grooming-validate response.
func persistGroomingProfile(ctx context.Context, meta kanban.CardMetadataWriter, cardID string,
	profile kanban.ComplexityProfile, ac kanban.AcCompletenessResult) {
	if meta == nil {
		return
	}
	payload := struct {
		ComplexityProfile kanban.ComplexityProfile    `json:"complexity_profile"`
		AcCompleteness    kanban.AcCompletenessResult `json:"ac_completeness"`
	}{ComplexityProfile: profile, AcCompleteness: ac}
	b, err := json.Marshal(payload)
	if err != nil {
		return
	}
	_ = meta.SetMetadata(ctx, cardID, kanban.GroomingProfileMetaKey, string(b))
}
