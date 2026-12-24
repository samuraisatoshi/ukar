package eventworkflowapp

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/eventworkflow"
	"gopkg.in/yaml.v3"
)

// ── YAML manifest shape ───────────────────────────────────────────────────────

type manifestYAML struct {
	Version  string `yaml:"version"`
	Kind     string `yaml:"kind"`
	Pipeline struct {
		Name        string `yaml:"name"`
		Description string `yaml:"description"`
		Session     *struct {
			Collection    string   `yaml:"collection"`
			Database      string   `yaml:"database"`
			States        []string `yaml:"states"`
			TerminalStates []string `yaml:"terminal_states"`
			InitialState  string   `yaml:"initial_state"`
			Transitions   []struct {
				From    string `yaml:"from"`
				To      string `yaml:"to"`
				Trigger string `yaml:"trigger"`
				Guard   string `yaml:"guard"`
			} `yaml:"transitions"`
		} `yaml:"session"`
		Stages []struct {
			Name        string `yaml:"name"`
			Description string `yaml:"description"`
			Service     string `yaml:"service"`
			InputTopic  string `yaml:"input_topic"`
			OutputTopic string `yaml:"output_topic"`
		} `yaml:"stages"`
	} `yaml:"pipeline"`
	Topics map[string]struct {
		Name       string `yaml:"name"`
		Publisher  string `yaml:"publisher"`
		Subscriber string `yaml:"subscriber"`
		Dlq        string `yaml:"dlq"`
	} `yaml:"topics"`
	Subscriptions map[string]struct {
		Topic              string `yaml:"topic"`
		Type               string `yaml:"type"`
		Endpoint           string `yaml:"endpoint"`
		AckDeadlineSeconds int    `yaml:"ack_deadline_seconds"`
		RetryPolicy        *struct {
			MinBackoffSeconds int `yaml:"min_backoff_seconds"`
			MaxBackoffSeconds int `yaml:"max_backoff_seconds"`
		} `yaml:"retry_policy"`
		Oidc *struct {
			ServiceAccount string `yaml:"service_account"`
			Audience       string `yaml:"audience"`
		} `yaml:"oidc"`
		Dlq *struct {
			DlqTopic           string `yaml:"dlq_topic"`
			MaxDeliveryAttempts int   `yaml:"max_delivery_attempts"`
		} `yaml:"dlq"`
	} `yaml:"subscriptions"`
	SessionOwnership *struct {
		Owners    []string `yaml:"owners"`
		NonOwners []string `yaml:"non_owners"`
	} `yaml:"session_ownership"`
	Invariants []string `yaml:"invariants"`
}

// readManifest parses event-workflow.ukar.yaml from workspaceDir.
func readManifest(workspaceDir string) (*eventworkflow.EventWorkflow, error) {
	primary := workspaceDir + "/event-workflow.ukar.yaml"
	data, err := os.ReadFile(primary)
	if err != nil {
		return nil, fmt.Errorf("eventworkflowapp: read manifest %q: %w", primary, err)
	}

	var m manifestYAML
	if err := yaml.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("eventworkflowapp: parse manifest: %w", err)
	}

	wf := &eventworkflow.EventWorkflow{
		ID:      workspaceDir,
		Name:    m.Pipeline.Name,
		Description: m.Pipeline.Description,
		Version: m.Version,
	}

	// Session
	if m.Pipeline.Session != nil {
		s := m.Pipeline.Session
		spec := &eventworkflow.SessionSpec{
			Collection:     s.Collection,
			Database:       s.Database,
			States:         s.States,
			TerminalStates: s.TerminalStates,
			InitialState:   s.InitialState,
		}
		for _, t := range s.Transitions {
			spec.Transitions = append(spec.Transitions, eventworkflow.StateTransition{
				From: t.From, To: t.To, Trigger: t.Trigger, Guard: t.Guard,
			})
		}
		wf.Session = spec
	}

	// Stages
	for _, st := range m.Pipeline.Stages {
		wf.Stages = append(wf.Stages, eventworkflow.PipelineStage{
			Name:        st.Name,
			Description: st.Description,
			Service:     st.Service,
			InputTopic:  st.InputTopic,
			OutputTopic: st.OutputTopic,
		})
	}

	// Topics
	for key, t := range m.Topics {
		name := t.Name
		if name == "" {
			name = key
		}
		_ = wf.AddTopic(eventworkflow.Topic{
			Key: key, Name: name,
			Publisher: t.Publisher, Subscriber: t.Subscriber,
			DlqTopic: t.Dlq,
		})
	}

	// Subscriptions
	for key, s := range m.Subscriptions {
		sub := eventworkflow.Subscription{
			Key:                key,
			Topic:              s.Topic,
			Type:               eventworkflow.SubscriptionType(s.Type),
			Endpoint:           s.Endpoint,
			AckDeadlineSeconds: s.AckDeadlineSeconds,
		}
		if sub.AckDeadlineSeconds == 0 {
			sub.AckDeadlineSeconds = 60
		}
		if s.RetryPolicy != nil {
			sub.RetryPolicy = &eventworkflow.RetryPolicy{
				MinBackoffSeconds: s.RetryPolicy.MinBackoffSeconds,
				MaxBackoffSeconds: s.RetryPolicy.MaxBackoffSeconds,
			}
		}
		if s.Oidc != nil {
			sub.Oidc = &eventworkflow.OidcConfig{
				ServiceAccount: s.Oidc.ServiceAccount,
				Audience:       s.Oidc.Audience,
			}
		}
		if s.Dlq != nil {
			sub.Dlq = &eventworkflow.DlqPolicy{
				DlqTopic:            s.Dlq.DlqTopic,
				MaxDeliveryAttempts: s.Dlq.MaxDeliveryAttempts,
			}
		}
		_ = wf.AddSubscription(sub)
	}

	// Session ownership
	if m.SessionOwnership != nil {
		wf.SessionOwnership = &eventworkflow.SessionOwnership{
			Owners:    m.SessionOwnership.Owners,
			NonOwners: m.SessionOwnership.NonOwners,
		}
	}

	// Invariants
	for _, inv := range m.Invariants {
		wf.Invariants = append(wf.Invariants, eventworkflow.Invariant{
			Type: eventworkflow.InvariantType(inv),
		})
	}

	return wf, nil
}

// ── ShowService ───────────────────────────────────────────────────────────────

// ShowService returns the event pipeline topology for a workspace.
type ShowService struct{}

// NewShowService constructs a ShowService.
func NewShowService() *ShowService { return &ShowService{} }

// Show reads event-workflow.ukar.yaml and returns the pipeline aggregate.
func (s *ShowService) Show(_ context.Context, workspaceDir string) (*eventworkflow.EventWorkflow, error) {
	return readManifest(workspaceDir)
}

// ── ValidateService ───────────────────────────────────────────────────────────

// ValidateService runs domain validation against the event workflow manifest.
type ValidateService struct{}

// NewValidateService constructs a ValidateService.
func NewValidateService() *ValidateService { return &ValidateService{} }

// Validate reads the manifest and returns structured validation findings.
func (s *ValidateService) Validate(_ context.Context, workspaceDir string) (eventworkflow.ValidationResult, error) {
	wf, err := readManifest(workspaceDir)
	if err != nil {
		return eventworkflow.ValidationResult{}, err
	}

	invErrs := wf.ValidateInvariants()
	var findings []eventworkflow.ValidationFinding
	for _, e := range invErrs {
		findings = append(findings, eventworkflow.ValidationFinding{
			Severity: "error",
			Check:    "invariant",
			Message:  e,
		})
	}

	// Structural checks
	if len(wf.Topics) == 0 {
		findings = append(findings, eventworkflow.ValidationFinding{
			Severity: "warning", Check: "structural", Message: "pipeline has no topics declared",
		})
	}
	if len(wf.Invariants) == 0 {
		findings = append(findings, eventworkflow.ValidationFinding{
			Severity: "info", Check: "structural",
			Message: "no invariants declared — consider adding SingleSubscriber and TerminalAbsorbing",
		})
	}

	// Session cycle detection (DFS)
	if wf.Session != nil {
		if cycleErr := detectSessionCycle(wf.Session); cycleErr != "" {
			findings = append(findings, eventworkflow.ValidationFinding{
				Severity: "error", Check: "session-cycle", Message: cycleErr,
			})
		}
	}

	errs := 0
	warns := 0
	for _, f := range findings {
		switch f.Severity {
		case "error":
			errs++
		case "warning":
			warns++
		}
	}

	return eventworkflow.ValidationResult{
		Valid:        errs == 0,
		ErrorCount:   errs,
		WarningCount: warns,
		Findings:     findings,
	}, nil
}

func detectSessionCycle(spec *eventworkflow.SessionSpec) string {
	adj := make(map[string][]string)
	for _, t := range spec.Transitions {
		adj[t.From] = append(adj[t.From], t.To)
	}
	visited := make(map[string]bool)
	inStack := make(map[string]bool)
	var dfs func(n string) bool
	dfs = func(n string) bool {
		visited[n] = true
		inStack[n] = true
		for _, nb := range adj[n] {
			if !visited[nb] {
				if dfs(nb) {
					return true
				}
			} else if inStack[nb] {
				return true
			}
		}
		inStack[n] = false
		return false
	}
	for _, state := range spec.States {
		if !visited[state] && dfs(state) {
			return fmt.Sprintf("session state machine contains a cycle involving state %q", state)
		}
	}
	return ""
}

// ── TopicAddService ───────────────────────────────────────────────────────────

// TopicAddRequest carries parameters for adding a topic.
type TopicAddRequest struct {
	WorkspaceDir string
	Key          string
	Name         string
	Publisher    string
	Subscriber   string
	Dlq          string
}

// TopicAddService generates YAML snippet for a new topic declaration.
type TopicAddService struct{}

// NewTopicAddService constructs a TopicAddService.
func NewTopicAddService() *TopicAddService { return &TopicAddService{} }

// Generate returns the YAML block to add to event-workflow.ukar.yaml.
func (s *TopicAddService) Generate(_ context.Context, req TopicAddRequest) (string, error) {
	if req.Key == "" {
		return "", fmt.Errorf("eventworkflowapp: topic key is required")
	}
	if req.Publisher == "" {
		return "", fmt.Errorf("eventworkflowapp: publisher is required")
	}
	if req.Subscriber == "" {
		return "", fmt.Errorf("eventworkflowapp: subscriber is required")
	}
	name := req.Name
	if name == "" {
		name = req.Key
	}
	var sb strings.Builder
	sb.WriteString("topics:\n")
	fmt.Fprintf(&sb, "  %s:\n", req.Key)
	fmt.Fprintf(&sb, "    name: %s\n", name)
	fmt.Fprintf(&sb, "    publisher: %s\n", req.Publisher)
	fmt.Fprintf(&sb, "    subscriber: %s\n", req.Subscriber)
	if req.Dlq != "" {
		fmt.Fprintf(&sb, "    dlq: %s\n", req.Dlq)
	} else {
		fmt.Fprintf(&sb, "    # WARNING: No DLQ configured — add dlq: %s-dlq\n", req.Key)
	}
	return sb.String(), nil
}

// ── SubscriptionAddService ────────────────────────────────────────────────────

// SubscriptionAddRequest carries parameters for adding a subscription.
type SubscriptionAddRequest struct {
	WorkspaceDir       string
	Key                string
	Topic              string
	SubType            string
	Endpoint           string
	AckDeadlineSeconds int
	OidcServiceAccount string
	DlqTopic           string
	MaxDeliveryAttempts int
}

// SubscriptionAddService generates YAML snippet for a new subscription.
type SubscriptionAddService struct{}

// NewSubscriptionAddService constructs a SubscriptionAddService.
func NewSubscriptionAddService() *SubscriptionAddService { return &SubscriptionAddService{} }

// Generate returns the YAML block to add to event-workflow.ukar.yaml.
func (s *SubscriptionAddService) Generate(_ context.Context, req SubscriptionAddRequest) (string, error) {
	if req.Key == "" {
		return "", fmt.Errorf("eventworkflowapp: subscription key is required")
	}
	if req.Topic == "" {
		return "", fmt.Errorf("eventworkflowapp: topic is required")
	}
	if req.Endpoint == "" {
		return "", fmt.Errorf("eventworkflowapp: endpoint is required")
	}
	ack := req.AckDeadlineSeconds
	if ack == 0 {
		ack = 60
	}
	subType := req.SubType
	if subType == "" {
		subType = "push"
	}
	var sb strings.Builder
	sb.WriteString("subscriptions:\n")
	fmt.Fprintf(&sb, "  %s:\n", req.Key)
	fmt.Fprintf(&sb, "    topic: %s\n", req.Topic)
	fmt.Fprintf(&sb, "    type: %s\n", subType)
	fmt.Fprintf(&sb, "    endpoint: %s\n", req.Endpoint)
	fmt.Fprintf(&sb, "    ack_deadline_seconds: %d\n", ack)
	if req.OidcServiceAccount != "" {
		sb.WriteString("    oidc:\n")
		fmt.Fprintf(&sb, "      service_account: %s\n", req.OidcServiceAccount)
	} else {
		sb.WriteString("    # WARNING: No OIDC configured — push subscriptions should use OIDC\n")
	}
	if req.DlqTopic != "" {
		attempts := req.MaxDeliveryAttempts
		if attempts == 0 {
			attempts = 5
		}
		sb.WriteString("    dlq:\n")
		fmt.Fprintf(&sb, "      dlq_topic: %s\n", req.DlqTopic)
		fmt.Fprintf(&sb, "      max_delivery_attempts: %d\n", attempts)
	}
	return sb.String(), nil
}

// ── SessionSpecService ────────────────────────────────────────────────────────

// SessionSpecService generates a TLA+ skeleton from the session state machine.
type SessionSpecService struct{}

// NewSessionSpecService constructs a SessionSpecService.
func NewSessionSpecService() *SessionSpecService { return &SessionSpecService{} }

// Generate produces a TLA+ skeleton for the session state machine.
func (s *SessionSpecService) Generate(_ context.Context, workspaceDir, sessionType string) (string, error) {
	wf, err := readManifest(workspaceDir)
	if err != nil {
		return "", err
	}
	if wf.Session == nil {
		return "No session state machine declared in event-workflow.ukar.yaml", nil
	}
	spec := wf.Session
	if sessionType == "" {
		sessionType = "Session"
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "---- MODULE %s ----\n", sessionType)
	sb.WriteString("EXTENDS Naturals, Sequences\n\n")
	sb.WriteString("VARIABLES state\n\n")
	fmt.Fprintf(&sb, "States == {%s}\n", joinQuoted(spec.States))
	fmt.Fprintf(&sb, "TerminalStates == {%s}\n", joinQuoted(spec.TerminalStates))
	fmt.Fprintf(&sb, "InitialState == \"%s\"\n\n", spec.InitialState)
	sb.WriteString("Init == state = InitialState\n\n")
	sb.WriteString("Next ==\n")
	for _, t := range spec.Transitions {
		fmt.Fprintf(&sb, "  \\/ (state = \"%s\" /\\ state' = \"%s\")  (* trigger: %s *)\n", t.From, t.To, t.Trigger)
	}
	sb.WriteString("\nSpec == Init /\\ [][Next]_state\n")
	sb.WriteString("\n(* Invariant: TerminalAbsorbing — terminal states never revert *)\n")
	sb.WriteString("TerminalAbsorbing == state \\in TerminalStates => state' = state\n")
	sb.WriteString("\n====\n")
	return sb.String(), nil
}

func joinQuoted(ss []string) string {
	quoted := make([]string, len(ss))
	for i, s := range ss {
		quoted[i] = fmt.Sprintf("%q", s)
	}
	return strings.Join(quoted, ", ")
}

// ── DiffService ───────────────────────────────────────────────────────────────

// DiffService compares manifest state against a cached snapshot.
//
// NOTE: event-workflow-diff is a stub — the TS original also does not implement
// real drift detection (requires external cache). Marked as not-implemented;
// future work should persist a snapshot on show/validate and compare on diff.
type DiffService struct {
	log *slog.Logger
}

// NewDiffService constructs a DiffService.
func NewDiffService(log *slog.Logger) *DiffService {
	if log == nil {
		log = slog.Default()
	}
	return &DiffService{log: log}
}

// Diff returns a not-implemented stub result with an explanatory note.
func (s *DiffService) Diff(_ context.Context, workspaceDir string) (eventworkflow.DiffResult, error) {
	s.log.Warn("event-workflow-diff called but not implemented",
		"workspaceDir", workspaceDir,
		"note", "requires snapshot cache — architectural decision pending")
	return eventworkflow.DiffResult{
		Status: "not-implemented",
		Note:   "event-workflow diff requires a persisted snapshot cache; not yet implemented in this port",
	}, nil
}
