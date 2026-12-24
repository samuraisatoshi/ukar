package icg

import (
	"fmt"
	"strings"
)

// KnownProviders is the closed set of providers. ukar marks a logical type with no cloud resource.
var KnownProviders = map[string]bool{"gcp": true, "aws": true, "azure": true, "cloudflare": true, "mongodb_atlas": true, "ukar": true}

// Resource key reasons (CD-ICG-ENTITY-IDENTITY). A reason that starts with "no_" gives no key.
const (
	KeyFromEmail            = "email"
	KeyFromShortNameProject = "short_name_and_project"
	KeyFromScope            = "scope"
	KeyNoScope              = "no_scope"
	KeyNoProvider           = "no_provider"
)

// GlobalScope is the scope of a key whose name is unique across all accounts, such as a service account e-mail.
const GlobalScope = "global"

// validateProviders refuses an unknown provider, a type with no provider and a type with two providers.
func (t TBox) validateProviders() error {
	seen := map[string]string{}
	for _, p := range sortedKeys(t.Providers) {
		if !KnownProviders[p] {
			return fmt.Errorf("%w: unknown provider %q", ErrTBoxInvalid, p)
		}
		for _, typeID := range t.Providers[p] {
			if _, ok := t.Types[typeID]; !ok {
				return fmt.Errorf("%w: provider %q names unknown type %q", ErrTBoxInvalid, p, typeID)
			}
			if other, ok := seen[typeID]; ok {
				return fmt.Errorf("%w: type %q has providers %q and %q", ErrTBoxInvalid, typeID, other, p)
			}
			seen[typeID] = p
		}
	}
	for _, typeID := range sortedKeys(t.Types) {
		if _, ok := seen[typeID]; !ok {
			return fmt.Errorf("%w: type %q has no provider", ErrTBoxInvalid, typeID)
		}
	}
	return nil
}

// ProviderOf gives the provider of typeID, or false for a type that the TBox does not map.
func (t TBox) ProviderOf(typeID string) (string, bool) {
	for p, types := range t.Providers {
		for _, id := range types {
			if id == typeID {
				return p, true
			}
		}
	}
	return "", false
}

// KeyInput is the evidence of one resource: its type, name, e-mail (for an identity) and account scope.
// The scope is the GCP project, AWS account, Azure subscription or Cloudflare account. Empty means unknown.
type KeyInput struct {
	TypeID string
	Name   string
	Email  string
	Scope  string
}

// ResourceKey gives the canonical key provider/scope/type/name and the reason, or "" and a no_ reason.
// It never joins on partial evidence: an unknown scope gives no key, except for a globally unique e-mail.
func (t TBox) ResourceKey(in KeyInput) (string, string) {
	provider, ok := t.ProviderOf(in.TypeID)
	if !ok {
		return "", KeyNoProvider
	}
	if provider == "gcp" && in.TypeID == "service_account" {
		email, reason := gcpServiceAccountEmail(in)
		if email == "" {
			return "", reason
		}
		return strings.Join([]string{provider, GlobalScope, in.TypeID, email}, "/"), reason
	}
	scope := strings.ToLower(strings.TrimSpace(in.Scope))
	name := strings.TrimSpace(in.Name) // keep the case: many cloud names are case-sensitive, and a fold can merge two resources
	if scope == "" || name == "" {
		return "", KeyNoScope
	}
	return strings.Join([]string{provider, scope, in.TypeID, name}, "/"), KeyFromScope
}

// gcpServiceAccountEmail gives the full lower-case e-mail of a GCP service account.
// An e-mail in the email field or in the name wins. A short name gives an e-mail only with a known project.
func gcpServiceAccountEmail(in KeyInput) (string, string) {
	for _, s := range []string{in.Email, in.Name} {
		if s = strings.ToLower(strings.TrimSpace(s)); strings.Contains(s, "@") {
			return s, KeyFromEmail
		}
	}
	name, scope := strings.ToLower(strings.TrimSpace(in.Name)), strings.ToLower(strings.TrimSpace(in.Scope))
	if name == "" || scope == "" {
		return "", KeyNoScope
	}
	return name + "@" + scope + ".iam.gserviceaccount.com", KeyFromShortNameProject
}
