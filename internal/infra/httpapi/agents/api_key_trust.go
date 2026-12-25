package agentshttp

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"

	appregistry "github.com/samuraisatoshi/ukar/internal/app/agentregistry"
	domain "github.com/samuraisatoshi/ukar/internal/domain/agentregistry"
	"github.com/samuraisatoshi/ukar/internal/domain/rbac"
)

// APIKeyIdentityBinder binds each (workspace_id, alias) claimed by a scoped remote
// mcp_api_key to that key's KeyID so two remote bots cannot impersonate each
// other under UKAR_A2A_ENFORCE=enforce (ADR-017).
type APIKeyIdentityBinder struct {
	mu      sync.Mutex
	byAlias map[string]string
}

// NewAPIKeyIdentityBinder constructs an empty in-memory alias-to-key binder.
func NewAPIKeyIdentityBinder() *APIKeyIdentityBinder {
	return &APIKeyIdentityBinder{byAlias: make(map[string]string)}
}

func aliasKey(ws, alias string) string {
	return strings.ToLower(strings.TrimSpace(ws)) + "\x00" + strings.ToLower(strings.TrimSpace(alias))
}

// BindOrVerify binds (ws, alias) to keyID on first use and rejects a different keyID.
func (b *APIKeyIdentityBinder) BindOrVerify(ws, alias, keyID string) bool {
	if b == nil || keyID == "" {
		return false
	}
	k := aliasKey(ws, alias)
	b.mu.Lock()
	defer b.mu.Unlock()
	if owner, exists := b.byAlias[k]; exists {
		return owner == keyID
	}
	b.byAlias[k] = keyID
	return true
}

// IsBoundToOther reports whether (ws, alias) is already bound to another keyID.
func (b *APIKeyIdentityBinder) IsBoundToOther(ws, alias, keyID string) bool {
	if b == nil || keyID == "" {
		return false
	}
	k := aliasKey(ws, alias)
	b.mu.Lock()
	defer b.mu.Unlock()
	owner, exists := b.byAlias[k]
	return exists && owner != keyID
}

// CheckOwner returns (ownerKeyID, exists) for inspection in tests.
func (b *APIKeyIdentityBinder) CheckOwner(ws, alias string) (string, bool) {
	if b == nil {
		return "", false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	v, ok := b.byAlias[aliasKey(ws, alias)]
	return v, ok
}

// apiKeyFromReq returns non-admin API key claims when authenticated via mcp_api_keys.
// Admin bearer tokens are not treated as scoped remote bot keys.
func apiKeyFromReq(r *http.Request) (rbac.APIKeyClaims, bool) {
	claims, ok := rbac.APIKeyClaimsFromContext(r.Context())
	if !ok || claims.IsAdmin || claims.KeyID == "" {
		return rbac.APIKeyClaims{}, false
	}
	return claims, true
}

// resolveCheckedWS enforces X-Ukar-Workspace precedence and rejects header/body
// mismatch with an error (HTTP 403).
func resolveCheckedWS(r *http.Request, bodyWS string) (string, error) {
	hdr := strings.TrimSpace(r.Header.Get("X-Ukar-Workspace"))
	body := strings.TrimSpace(bodyWS)
	if hdr != "" && body != "" && !strings.EqualFold(hdr, body) {
		return "", fmt.Errorf("workspace mismatch between X-Ukar-Workspace header and request body")
	}
	if hdr != "" {
		return hdr, nil
	}
	return body, nil
}

// apiKeyCanClaimAlias authorizes a scoped remote API key for (ws, alias) without
// allowing it to hijack an existing local UDS identity credential or another key's alias.
func apiKeyCanClaimAlias(ctx context.Context, gate *appregistry.IdentityGate, binder *APIKeyIdentityBinder, claims rbac.APIKeyClaims, ws, alias, secret string) bool {
	if ws == "" || !claims.AllowsWorkspace(ws) {
		return false
	}
	if alias == "" {
		return true
	}
	if binder == nil {
		return false
	}
	if _, owned := binder.CheckOwner(ws, alias); !owned {
		if gate != nil {
			if hasLocal, err := gate.HasEstablishedCredential(ctx, ws, alias); err != nil {
				return false
			} else if hasLocal {
				// Allow only if the caller also presents the valid local secret.
				if !gate.Authorize(ctx, ws, alias, secret, "api_key_claim") {
					return false
				}
			}
		}
	}
	return binder.BindOrVerify(ws, alias, claims.KeyID)
}

func formatCompactFromMessage(msg domain.InboxMessage, fallbackWS, fallbackAlias string) (string, error) {
	if decoded, err := domain.DecodeCompactWire(msg.Payload); err == nil {
		return domain.EncodeCompactWire(decoded)
	}
	ws := strings.TrimSpace(fallbackWS)
	if ws == "" {
		ws = "unknown"
	}
	from := strings.TrimSpace(fallbackAlias)
	if from == "" {
		from = "agent"
	}
	return domain.EncodeCompactWire(domain.CompactMessage{
		CompactStamp: domain.CompactStamp{
			WorkspaceID: ws,
			MessageID:   fmt.Sprintf("seq-%d", msg.Seq),
			FromAlias:   from,
			Verified:    false,
		},
		CompactBody: domain.CompactBody{
			Type:     domain.CompactStatus,
			Evidence: msg.Payload,
		},
	})
}
