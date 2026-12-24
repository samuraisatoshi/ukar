package eventworkflow

// InvariantType classifies a correctness invariant on an EventWorkflow.
type InvariantType string

const (
	InvariantSingleSubscriber    InvariantType = "SingleSubscriber"
	InvariantSessionOwnerOnly    InvariantType = "SessionOwnerOnly"
	InvariantTerminalAbsorbing   InvariantType = "TerminalAbsorbing"
	InvariantMonotonicProgress   InvariantType = "MonotonicProgress"
	InvariantNoDataLoss          InvariantType = "NoDataLoss"
	InvariantExactlyOnceDelivery InvariantType = "ExactlyOnceDelivery"
)

// SubscriptionType is the Pub/Sub delivery mechanism.
type SubscriptionType string

const (
	SubscriptionPush SubscriptionType = "push"
	SubscriptionPull SubscriptionType = "pull"
)

// Invariant is a correctness invariant declared on an event pipeline.
type Invariant struct {
	Type        InvariantType
	Description string
}

// RetryPolicy specifies backoff bounds for a Pub/Sub subscription.
type RetryPolicy struct {
	MinBackoffSeconds int
	MaxBackoffSeconds int
}

// DlqPolicy configures a dead-letter queue for a subscription.
type DlqPolicy struct {
	DlqTopic            string
	MaxDeliveryAttempts int
}

// OidcConfig is OIDC authentication for a push subscription.
type OidcConfig struct {
	ServiceAccount string
	Audience       string
}

// StateTransition is an edge in the session state machine.
type StateTransition struct {
	From    string
	To      string
	Trigger string
	Guard   string
}

// SessionSpec holds the full session state machine configuration.
type SessionSpec struct {
	Collection     string
	Database       string
	States         []string
	TerminalStates []string
	InitialState   string
	Transitions    []StateTransition
}

// SessionOwnership declares which services may update session state.
type SessionOwnership struct {
	Owners    []string
	NonOwners []string
}

// PipelineStage is a named processing stage.
type PipelineStage struct {
	Name        string
	Description string
	Service     string
	InputTopic  string
	OutputTopic string
}

// Valid reports whether t is a known InvariantType.
func (t InvariantType) Valid() bool {
	switch t {
	case InvariantSingleSubscriber, InvariantSessionOwnerOnly,
		InvariantTerminalAbsorbing, InvariantMonotonicProgress,
		InvariantNoDataLoss, InvariantExactlyOnceDelivery:
		return true
	}
	return false
}

// Valid reports whether t is a known SubscriptionType.
func (t SubscriptionType) Valid() bool {
	return t == SubscriptionPush || t == SubscriptionPull
}
