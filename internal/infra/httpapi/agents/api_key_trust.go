package agentshttp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"

	appregistry "github.com/samuraisatoshi/ukar/internal/app/agentregistry"
	domain "github.com/samuraisatoshi/ukar/internal/domain/agentregistry"
	"github.com/samuraisatoshi/ukar/internal/domain/rbac"
)

const (
	bindScopeAlias    = "alias"
	bindScopeSession  = "session"
	bindScopeInstance = "instance"
)

// APIKeyBindingStore persists remote API-key A2A ownership bindings (ADR-017).
type APIKeyBindingStore interface {
	Save(ctx context.Context, scope, wsLower, subjectLower, keyID string) error
	DeleteByKey(ctx context.Context, keyID string) error
}

// APIKeyIdentityBinder binds each (workspace, alias), session_id, and instance_id
// claimed by a scoped remote mcp_api_key to that key's KeyID so two remote bots
// cannot impersonate or drain each other under UKAR_A2A_ENFORCE=enforce (ADR-017).
type APIKeyIdentityBinder struct {
	mu      sync.Mutex
	entries map[string]string
	store   APIKeyBindingStore
}

// NewAPIKeyIdentityBinder constructs an empty in-memory identity-to-key binder.
func NewAPIKeyIdentityBinder() *APIKeyIdentityBinder {
	return &APIKeyIdentityBinder{entries: make(map[string]string)}
}

// WithStore attaches an optional persistent store.
func (b *APIKeyIdentityBinder) WithStore(s APIKeyBindingStore) *APIKeyIdentityBinder {
	b.mu.Lock()
	b.store = s
	b.mu.Unlock()
	return b
}

// Hydrate loads persisted bindings into memory at startup.
func (b *APIKeyIdentityBinder) Hydrate(scope, wsLower, subjectLower, keyID string) {
	if b == nil || keyID == "" {
		return
	}
	b.mu.Lock()
	b.entries[bindKey(scope, wsLower, subjectLower)] = keyID
	b.mu.Unlock()
}

func bindKey(scope, ws, subject string) string {
	return scope + "\x00" + strings.ToLower(strings.TrimSpace(ws)) + "\x00" + strings.ToLower(strings.TrimSpace(subject))
}

func (b *APIKeyIdentityBinder) bindOrVerify(ctx context.Context, scope, ws, subject, keyID string) bool {
	if b == nil || keyID == "" || strings.TrimSpace(subject) == "" {
		return false
	}
	wsL := strings.ToLower(strings.TrimSpace(ws))
	subL := strings.ToLower(strings.TrimSpace(subject))
	k := bindKey(scope, wsL, subL)
	b.mu.Lock()
	if owner, exists := b.entries[k]; exists {
		b.mu.Unlock()
		return owner == keyID
	}
	b.entries[k] = keyID
	st := b.store
	b.mu.Unlock()
	if st != nil {
		if err := st.Save(ctx, scope, wsL, subL, keyID); err != nil {
			b.mu.Lock()
			delete(b.entries, k)
			b.mu.Unlock()
			return false
		}
	}
	return true
}

func (b *APIKeyIdentityBinder) owns(scope, ws, subject, keyID string) bool {
	if b == nil || keyID == "" || strings.TrimSpace(subject) == "" {
		return false
	}
	b.mu.Lock()
	owner, exists := b.entries[bindKey(scope, ws, subject)]
	b.mu.Unlock()
	return exists && owner == keyID
}

func (b *APIKeyIdentityBinder) hasOwner(scope, ws, subject string) (string, bool) {
	if b == nil {
		return "", false
	}
	b.mu.Lock()
	owner, exists := b.entries[bindKey(scope, ws, subject)]
	b.mu.Unlock()
	return owner, exists
}

// BindOrVerify binds (ws, alias) to keyID on first use and rejects a different keyID.
func (b *APIKeyIdentityBinder) BindOrVerify(ws, alias, keyID string) bool {
	return b.bindOrVerify(context.Background(), bindScopeAlias, ws, alias, keyID)
}

// BindOrVerifyCtx persists (ws, alias) -> keyID when a store is wired.
func (b *APIKeyIdentityBinder) BindOrVerifyCtx(ctx context.Context, ws, alias, keyID string) bool {
	return b.bindOrVerify(ctx, bindScopeAlias, ws, alias, keyID)
}

// BindOrVerifySession binds sessionID -> keyID.
func (b *APIKeyIdentityBinder) BindOrVerifySession(ctx context.Context, sessionID, keyID string) bool {
	return b.bindOrVerify(ctx, bindScopeSession, "", sessionID, keyID)
}

// BindOrVerifyInstance binds instanceID -> keyID.
func (b *APIKeyIdentityBinder) BindOrVerifyInstance(ctx context.Context, instanceID, keyID string) bool {
	return b.bindOrVerify(ctx, bindScopeInstance, "", instanceID, keyID)
}

// OwnsAlias reports whether keyID explicitly owns (ws, alias).
func (b *APIKeyIdentityBinder) OwnsAlias(ws, alias, keyID string) bool {
	return b.owns(bindScopeAlias, ws, alias, keyID)
}

// OwnsSession reports whether keyID explicitly owns sessionID.
func (b *APIKeyIdentityBinder) OwnsSession(sessionID, keyID string) bool {
	return b.owns(bindScopeSession, "", sessionID, keyID)
}

// OwnsInstance reports whether keyID explicitly owns instanceID.
func (b *APIKeyIdentityBinder) OwnsInstance(instanceID, keyID string) bool {
	return b.owns(bindScopeInstance, "", instanceID, keyID)
}

// IsBoundToOther reports whether (ws, alias) is already bound to another keyID.
func (b *APIKeyIdentityBinder) IsBoundToOther(ws, alias, keyID string) bool {
	owner, exists := b.hasOwner(bindScopeAlias, ws, alias)
	return exists && owner != keyID
}

// CheckOwner returns (ownerKeyID, exists) for inspection in tests.
func (b *APIKeyIdentityBinder) CheckOwner(ws, alias string) (string, bool) {
	return b.hasOwner(bindScopeAlias, ws, alias)
}

// UnbindKey deletes every in-memory and persisted binding owned by keyID.
func (b *APIKeyIdentityBinder) UnbindKey(ctx context.Context, keyID string) error {
	if b == nil || keyID == "" {
		return nil
	}
	b.mu.Lock()
	for k, v := range b.entries {
		if v == keyID {
			delete(b.entries, k)
		}
	}
	st := b.store
	b.mu.Unlock()
	if st != nil {
		return st.DeleteByKey(ctx, keyID)
	}
	return nil
}

// apiKeyFromReq returns non-admin API key claims when authenticated via mcp_api_keys.
// Fails closed (denied=true) if non-admin claims lack a KeyID (LOW-1).
func apiKeyFromReq(r *http.Request) (claims rbac.APIKeyClaims, hasKey bool, denied bool) {
	c, ok := rbac.APIKeyClaimsFromContext(r.Context())
	if !ok || c.IsAdmin {
		return rbac.APIKeyClaims{}, false, false
	}
	if strings.TrimSpace(c.KeyID) == "" {
		return rbac.APIKeyClaims{}, true, true
	}
	return c, true, false
}

// resolveCheckedWS enforces X-Ukar-Workspace precedence and rejects header/body mismatch.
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
	if _, owned := binder.CheckOwner(ws, alias); !owned && gate != nil {
		hasLocal, err := gate.HasEstablishedCredential(ctx, ws, alias)
		if err != nil {
			return false
		}
		if hasLocal && !gate.Authorize(ctx, ws, alias, secret, "api_key_claim") {
			return false
		}
	}
	return binder.BindOrVerifyCtx(ctx, ws, alias, claims.KeyID)
}

func apiKeyCanAccessAlias(ctx context.Context, gate *appregistry.IdentityGate, binder *APIKeyIdentityBinder, claims rbac.APIKeyClaims, ws, alias string) bool {
	if ws == "" || !claims.AllowsWorkspace(ws) || binder == nil {
		return false
	}
	if binder.OwnsAlias(ws, alias, claims.KeyID) {
		return true
	}
	if _, owned := binder.CheckOwner(ws, alias); owned {
		return false
	}
	if gate != nil {
		if hasLocal, err := gate.HasEstablishedCredential(ctx, ws, alias); err != nil || hasLocal {
			return false
		}
	}
	return false
}

// compactWireEnvelope marks server-originated UAP/1 payloads in inbox persistence
// so client-supplied plain text can never smuggle forged UAP/1 headers (BLOCKER-1).
type compactWireEnvelope struct {
	CompactWire bool   `json:"compact_wire"`
	WorkspaceID string `json:"workspace_id"`
	FromAlias   string `json:"from_alias"`
	Verified    bool   `json:"verified"`
}

func formatCompactFromMessage(msg domain.InboxMessage, fallbackWS string) (string, error) {
	if len(msg.Envelope) > 0 {
		var meta compactWireEnvelope
		if err := json.Unmarshal(msg.Envelope, &meta); err == nil && meta.CompactWire {
			if decoded, derr := domain.DecodeCompactWire(msg.Payload); derr == nil {
				decoded.WorkspaceID = meta.WorkspaceID
				decoded.FromAlias = meta.FromAlias
				decoded.Verified = false
				return domain.EncodeCompactWire(decoded)
			}
		}
	}
	ws := strings.TrimSpace(fallbackWS)
	if ws == "" {
		ws = "unknown"
	}
	return domain.EncodeCompactWire(domain.CompactMessage{
		CompactStamp: domain.CompactStamp{
			WorkspaceID: ws,
			MessageID:   fmt.Sprintf("seq-%d", msg.Seq),
			FromAlias:   "untrusted",
			Verified:    false,
		},
		CompactBody: domain.CompactBody{
			Type:     domain.CompactStatus,
			Evidence: msg.Payload,
		},
	})
}

func encodeCompactPayload(reqWS, fromAlias string, body domain.CompactBody) (payload string, marker []byte, err error) {
	encoded, err := domain.EncodeCompactWire(domain.CompactMessage{
		CompactStamp: domain.CompactStamp{
			WorkspaceID: reqWS,
			MessageID:   generateUUID(),
			FromAlias:   fromAlias,
			Verified:    false, // server never trusts client-claimed verification
		},
		CompactBody: body,
	})
	if err != nil {
		return "", nil, err
	}
	// Persist server-originated marker so plain messages cannot smuggle forged UAP/1 (BLOCKER-1).
	m, _ := json.Marshal(compactWireEnvelope{
		CompactWire: true,
		WorkspaceID: reqWS,
		FromAlias:   fromAlias,
		Verified:    false,
	})
	return encoded, m, nil
}

func targetWorkspaceFor(roster *appregistry.SessionRoster, target string) (string, bool) {
	if roster == nil || target == "" {
		return "", false
	}
	if ws, ok := roster.WorkspaceForSession(target); ok && ws != "" {
		return ws, true
	}
	for _, e := range roster.List() {
		if strings.EqualFold(e.Alias, target) || e.SessionID == target {
			if e.WorkspaceID != "" {
				return e.WorkspaceID, true
			}
		}
	}
	return "", false
}
