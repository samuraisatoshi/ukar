package rbac

// RbacDecision is the value object returned by PolicyEngine.Decide.
type RbacDecision struct {
	Role        string   // matched role name, or "DryRun"
	DeniedTools []string // tool names blocked for this identity
	IsDryRun    bool
}

// RbacDecisionError signals fail-closed access denial. It must never be
// swallowed — callers are expected to surface it as an error to the user.
type RbacDecisionError struct {
	Message string
}

func (e *RbacDecisionError) Error() string { return e.Message }
