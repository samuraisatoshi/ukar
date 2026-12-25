package workerfactory

import (
	"fmt"
	"strings"

	domain "github.com/samuraisatoshi/ukar/internal/domain/workerfactory"
)

// ResolveRoute selects the deterministic execution mode without silent cross-workspace
// fallback (ADR-016). Empty factory defaults to native harness subagent.
func ResolveRoute(req domain.WorkerRequest, st domain.FactoryStatus) (domain.ResolvedRoute, error) {
	if strings.TrimSpace(req.WorkspaceID) == "" || strings.TrimSpace(req.GitRoot) == "" {
		return domain.ResolvedRoute{}, fmt.Errorf("workspace_id and git_root are required (no boot-CWD fallback)")
	}
	factory := domain.FactoryID(strings.ToLower(strings.TrimSpace(string(req.Factory))))
	if factory == "" || factory == domain.FactoryNative {
		return domain.ResolvedRoute{
			Factory:  domain.FactoryNative,
			AuthMode: domain.AuthNone,
			Reason:   "native harness subagent default",
		}, nil
	}
	switch req.PreferredAuth {
	case domain.AuthACPStdio:
		if st.HasLocalCLI && st.LocalAuthReady && st.SupportsACP {
			return domain.ResolvedRoute{Factory: factory, AuthMode: domain.AuthACPStdio, Reason: "explicit local ACP stdio"}, nil
		}
		return domain.ResolvedRoute{}, fmt.Errorf("%w: %s acp_stdio unavailable", domain.ErrNoAuthConfigured, factory)
	case domain.AuthLocalHeadless:
		if st.HasLocalCLI && st.LocalAuthReady {
			return domain.ResolvedRoute{Factory: factory, AuthMode: domain.AuthLocalHeadless, Reason: "explicit local headless CLI"}, nil
		}
		return domain.ResolvedRoute{}, fmt.Errorf("%w: %s local_headless unavailable", domain.ErrNoAuthConfigured, factory)
	case domain.AuthAPIKeySDK:
		if st.APIKeyConfigured && st.SupportsSDK {
			return domain.ResolvedRoute{Factory: factory, AuthMode: domain.AuthAPIKeySDK, Reason: "explicit API key pure-Go SDK"}, nil
		}
		return domain.ResolvedRoute{}, fmt.Errorf("%w: %s api_key_sdk unavailable", domain.ErrNoAuthConfigured, factory)
	case "":
		// Auto: prefer zero-key local auth (ACP stdio verified on grok 2.0.21 & agy 1.6.2),
		// then pure-Go API-key SDK (zero CLI dependency).
		if st.HasLocalCLI && st.LocalAuthReady && st.SupportsACP {
			return domain.ResolvedRoute{Factory: factory, AuthMode: domain.AuthACPStdio, Reason: "local auth + ACP stdio"}, nil
		}
		if st.HasLocalCLI && st.LocalAuthReady {
			return domain.ResolvedRoute{Factory: factory, AuthMode: domain.AuthLocalHeadless, Reason: "local auth headless CLI"}, nil
		}
		if st.APIKeyConfigured && st.SupportsSDK {
			return domain.ResolvedRoute{Factory: factory, AuthMode: domain.AuthAPIKeySDK, Reason: "API key pure-Go SDK"}, nil
		}
		return domain.ResolvedRoute{}, fmt.Errorf("%w: %s", domain.ErrNoAuthConfigured, factory)
	default:
		return domain.ResolvedRoute{}, fmt.Errorf("%w: %q", domain.ErrUnsupportedAuth, req.PreferredAuth)
	}
}
