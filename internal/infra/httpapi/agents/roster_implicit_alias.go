package agentshttp

import (
	"fmt"
	"net/http"

	appregistry "github.com/samuraisatoshi/ukar/internal/app/agentregistry"
)

// rosterAnnounceResp is the roster entry plus a notice when the announce did not get what it
// implied (CD-A2A-ANNOUNCE-IMPLICIT-ALIAS). The entry's own fields stay where they were.
type rosterAnnounceResp struct {
	appregistry.RosterEntry
	Notice string `json:"notice,omitempty"`
}

// implicitAlias decides what an announce that named no alias may take. The workspace default
// alias is a default, not a claim: a session that already holds an alias keeps it; when another
// live session holds the default, or the identity behind it has a credential the caller did not
// present, the session joins the roster without the alias and the notice says why. A secret that
// is presented and wrong is a failed authentication and is denied. Only this implicit claim is
// softened: an explicit alias, and the trusted channel exemption, are decided by the gate as before.
func (h *AgentRosterHandlers) implicitAlias(r *http.Request, workspaceID, alias string, req rosterAnnounceReq) (granted, notice string, denied bool) {
	if h.roster.SessionAlias(req.SessionID) != "" {
		return "", "", false // it has its own alias; nothing is claimed
	}
	if !h.roster.FallbackClaimable(workspaceID, alias, req.SessionID) {
		return "", takenAliasNotice(alias, req.Client), false
	}
	if h.gate == nil {
		return alias, "", false
	}
	secret := r.Header.Get(identitySecretHeader)
	if h.gate.AuthorizeChannel(r.Context(), workspaceID, alias, secret, "announce", h.trustedChannel(r)) {
		return alias, "", false
	}
	if secret != "" {
		return "", "", true
	}
	return "", credentialAliasNotice(alias, req.Client), false
}

func takenAliasNotice(alias, client string) string {
	return fmt.Sprintf("workspace alias %q is held by another live session, so this session joined the roster without an alias; choose one with agent.iam, for example %q",
		alias, suggestedAlias(alias, client))
}

func credentialAliasNotice(alias, client string) string {
	return fmt.Sprintf("workspace alias %q belongs to an identity with a credential that was not presented, so this session joined the roster without an alias; present %s to take it, or choose another with agent.iam, for example %q",
		alias, identitySecretHeader, suggestedAlias(alias, client))
}

// suggestedAlias is the workspace alias with the client appended, kept within the 64 characters an alias may have.
func suggestedAlias(alias, client string) string {
	if client == "" {
		client = "session"
	}
	s := alias + "@" + client
	if len(s) > 64 {
		s = s[:64]
	}
	return s
}
