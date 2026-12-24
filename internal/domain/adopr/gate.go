package adopr

// gate.go — the security surface gate of PR create and merge (CD-SECSURF-FIREBASE-PR-GATE).

import "errors"

// ErrSecurityGate marks a PR that the security surface gate refused, or a gate that could not decide. HTTP 422.
var ErrSecurityGate = errors.New("adopr: security surface gate refused the pull request")

// GateRequest is what the gate judges: the head commit of the source and the commit of the target branch.
type GateRequest struct {
	ProjectID    string
	RepositoryID string
	TargetBranch string
	SourceCommit string
	TargetCommit string
}
