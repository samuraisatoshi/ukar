package azurecred

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	domain "github.com/samuraisatoshi/ukar/internal/domain/azurecred"
)

const (
	msalDeviceAuthURL    = "https://login.microsoftonline.com/%s/oauth2/v2.0/devicecode"
	adoScope             = "499b84ac-1321-427f-aa17-267ca6975798/.default offline_access"
	msalDefaultClientID  = "872cd9fa-d31f-45e0-9eab-6e460a02d1f" // Azure CLI public client
)

// MSALAdapter handles OAuth2 device-flow authentication via Azure AD.
// All tokens and IDs are read from CredentialStore — never from env vars.
type MSALAdapter struct {
	store  domain.CredentialStore
	client *http.Client
}

// NewMSALAdapter constructs an MSALAdapter.
func NewMSALAdapter(store domain.CredentialStore) *MSALAdapter {
	return &MSALAdapter{store: store, client: &http.Client{Timeout: 15 * time.Second}}
}

// Status decodes the JWT expiry from the stored access token without verifying the signature.
func (a *MSALAdapter) Status(_ context.Context) (domain.CredentialStatus, error) {
	token, err := a.store.Get("msal/access_token")
	if err != nil {
		return domain.CredentialStatus{
			Type: domain.CredentialTypeMSAL, Valid: false,
			MaskedValue: "(not configured)",
			Message:     "no MSAL token stored — use Settings → Credentials to configure",
		}, nil
	}

	exp, err := jwtExpiry(token)
	if err != nil {
		return domain.CredentialStatus{
			Type: domain.CredentialTypeMSAL, Valid: false,
			MaskedValue: domain.Mask(token),
			Message:     "cannot decode token expiry: " + err.Error(),
		}, nil
	}

	now := time.Now().UTC()
	if now.After(exp) {
		return domain.CredentialStatus{
			Type: domain.CredentialTypeMSAL, Valid: false,
			MaskedValue: domain.Mask(token),
			ExpiresAt:   &exp,
			Message:     fmt.Sprintf("token expired at %s", exp.Format(time.RFC3339)),
		}, nil
	}

	return domain.CredentialStatus{
		Type:        domain.CredentialTypeMSAL,
		Valid:       true,
		MaskedValue: domain.Mask(token),
		ExpiresAt:   &exp,
		Message:     fmt.Sprintf("valid — expires %s", exp.Format(time.RFC3339)),
	}, nil
}

// Rotate initiates OAuth2 device flow and returns the verification URL + user code.
func (a *MSALAdapter) Rotate(ctx context.Context) (domain.RotateInstruction, error) {
	tenantID, err := a.store.Get("msal/tenant_id")
	if err != nil {
		return domain.RotateInstruction{}, fmt.Errorf("msal: tenant_id not configured — use Settings → Credentials")
	}

	clientID, err := a.store.Get("msal/client_id")
	if err != nil || clientID == "" {
		clientID = msalDefaultClientID
	}

	deviceURL := fmt.Sprintf(msalDeviceAuthURL, tenantID)
	body := url.Values{
		"client_id": {clientID},
		"scope":     {adoScope},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, deviceURL,
		strings.NewReader(body.Encode()))
	if err != nil {
		return domain.RotateInstruction{}, fmt.Errorf("msal: build device auth request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := a.client.Do(req)
	if err != nil {
		return domain.RotateInstruction{}, fmt.Errorf("msal: device auth request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return domain.RotateInstruction{}, fmt.Errorf("msal: device auth returned HTTP %d", resp.StatusCode)
	}

	var dc struct {
		UserCode        string `json:"user_code"`
		VerificationURI string `json:"verification_uri"`
		ExpiresIn       int    `json:"expires_in"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&dc); err != nil {
		return domain.RotateInstruction{}, fmt.Errorf("msal: decode device auth response: %w", err)
	}

	return domain.RotateInstruction{
		Type:            domain.CredentialTypeMSAL,
		VerificationURI: dc.VerificationURI,
		UserCode:        dc.UserCode,
		ExpiresInSec:    dc.ExpiresIn,
		Message: fmt.Sprintf(
			"Visit %s and enter code %s (expires in %ds). "+
				"After authorizing, paste the token in Settings → Credentials → MSAL.",
			dc.VerificationURI, dc.UserCode, dc.ExpiresIn,
		),
	}, nil
}

// Test calls MS Graph /me with the stored access token and measures latency.
func (a *MSALAdapter) Test(ctx context.Context) (domain.TestResult, error) {
	token, err := a.store.Get("msal/access_token")
	if err != nil {
		return domain.TestResult{Type: domain.CredentialTypeMSAL, OK: false,
			Message: "no MSAL token stored — use Settings → Credentials to configure"}, nil
	}

	start := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		"https://graph.microsoft.com/v1.0/me", nil)
	if err != nil {
		return domain.TestResult{Type: domain.CredentialTypeMSAL, OK: false,
			Message: "build request: " + err.Error()}, nil
	}
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := a.client.Do(req)
	latency := time.Since(start).Milliseconds()
	if err != nil {
		return domain.TestResult{Type: domain.CredentialTypeMSAL, OK: false,
			LatencyMs: latency, Message: "request failed"}, nil
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return domain.TestResult{Type: domain.CredentialTypeMSAL, OK: false,
			LatencyMs: latency, Message: fmt.Sprintf("MS Graph returned HTTP %d", resp.StatusCode)}, nil
	}

	var me struct {
		UserPrincipalName string `json:"userPrincipalName"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&me)

	return domain.TestResult{
		Type:      domain.CredentialTypeMSAL,
		OK:        true,
		LatencyMs: latency,
		UserName:  me.UserPrincipalName,
		Message:   "MS Graph /me succeeded",
	}, nil
}

// ── helpers ───────────────────────────────────────────────────────────────────

// jwtExpiry decodes the `exp` claim from a JWT without verifying the signature.
// Used only for expiry display — NOT for authorization decisions.
func jwtExpiry(token string) (time.Time, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return time.Time{}, fmt.Errorf("not a JWT (expected 3 parts)")
	}
	payload := parts[1]
	switch len(payload) % 4 {
	case 2:
		payload += "=="
	case 3:
		payload += "="
	}
	raw, err := base64.URLEncoding.DecodeString(payload)
	if err != nil {
		return time.Time{}, fmt.Errorf("base64 decode: %w", err)
	}
	var claims struct {
		Exp int64 `json:"exp"`
	}
	if err := json.Unmarshal(raw, &claims); err != nil {
		return time.Time{}, fmt.Errorf("unmarshal claims: %w", err)
	}
	if claims.Exp == 0 {
		return time.Time{}, fmt.Errorf("exp claim missing")
	}
	return time.Unix(claims.Exp, 0).UTC(), nil
}


// compile-time assertion.
var _ domain.CredentialProvider = (*MSALAdapter)(nil)
