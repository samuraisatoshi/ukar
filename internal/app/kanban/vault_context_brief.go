package kbapp

import (
	"context"
	"fmt"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// vaultContextThreshold is the minimum similarity score for a vault hit to be
// included in the context brief. Set lower than the blocking gate (0.82) to
// surface related but non-duplicate docs.
const vaultContextThreshold = float32(0.60)

// vaultContextMaxHits caps the advisory list to avoid overwhelming the agent.
const vaultContextMaxHits = 3

// vaultContextBrief searches the vault for chunks similar to the card and
// returns a formatted advisory string with up to vaultContextMaxHits results.
// Returns "" when the port is nil, the vault is empty, or no result clears the
// threshold — callers can append this directly to Action.Advisory without
// checking for empty (an empty append is a no-op).
func vaultContextBrief(ctx context.Context, c kanban.Card, port VaultRAGPort) string {
	if port == nil {
		return ""
	}
	query := buildSearchQuery(c.Title, c.Description)
	domain := c.Metadata["domain"]

	hits, err := port.Search(ctx, query, domain, vaultContextMaxHits*3)
	if err != nil {
		return ""
	}

	var lines []string
	for _, h := range hits {
		if h.Score < vaultContextThreshold {
			continue
		}
		ref := h.Title
		if h.CardID != "" {
			ref += " (" + h.CardID + ")"
		}
		lines = append(lines, fmt.Sprintf("[%d] %s score:%.2f", len(lines)+1, ref, h.Score))
		if len(lines) >= vaultContextMaxHits {
			break
		}
	}
	if len(lines) == 0 {
		return ""
	}
	return "vault-context: " + strings.Join(lines, " | ")
}
