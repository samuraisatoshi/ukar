package icgapp

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/runbook"
)

// ErrUnsupportedEntityType is returned for an Entity.TypeID this renderer
// does not know how to render yet — same sentinel-error convention as
// depapp.ErrUnsupportedWorkload (internal/app/deploy/gcloud_renderer.go).
var ErrUnsupportedEntityType = fmt.Errorf("icgapp: entity type not supported by the terraform step renderer yet")

// errBadIdentifier marks an entity Name/Metadata value that fails the strict
// identifier charset — it would become a command WORD, so quoting alone is
// not enough trust (same threat model as depapp's validateIdentifiers).
var errBadIdentifier = fmt.Errorf("icgapp: entity value is not a safe identifier")

// identRe accepts GCP-resource-ish identifiers (bucket/SA/subscription names):
// first char alphanumeric, then alphanumeric/dot/underscore/dash. Identical
// to depapp's nameRe (internal/app/deploy/gcloud_renderer.go:58) — proven in
// production, deliberately reused rather than re-derived.
var identRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// roleRe accepts IAM role ids (roles/x.y or projects/.../roles/custom).
var roleRe = regexp.MustCompile(`^[A-Za-z0-9._/-]+$`)

// memberRe accepts an IAM principal (type:identifier) or the two GCP wildcards.
var memberRe = regexp.MustCompile(`^(allUsers|allAuthenticatedUsers|[a-zA-Z]+:[A-Za-z0-9._@-]+)$`)

// resourceTypeRe restricts iam_binding.Metadata.ResourceType to the kinds this
// renderer knows how to bind (each maps to a different gcloud subcommand).
var resourceTypeRe = regexp.MustCompile(`^(bucket|service_account|project)$`)

// shellQuote wraps s in POSIX single quotes — the only safe shell quoting
// (nothing expands inside single quotes); identical to depapp's shellQuote.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// withCredentialPreamble prepends a fresh GCP access-token export to cmd.
//
// Root cause (agent-acme-api incident, ~40 lost tool calls): each runbook
// step runs in its OWN bash subprocess (cmd/ukar-cli/engine.go Engine.runStep
// → exec.CommandContext per step) — env exported by one step is invisible to
// the next. A separate "credential setup" step is therefore structurally
// useless. Every command that may need a token must acquire it inline, in
// the SAME subprocess, every time. The export itself never prints the token
// (export is silent; command substitution captures without echo), so the
// value never reaches the step's captured stdout/stderr log, and only the
// acquisition COMMAND — never the token itself — is what gets persisted in
// the runbook.
func withCredentialPreamble(cmd string) string {
	return "export GOOGLE_OAUTH_ACCESS_TOKEN=$(gcloud auth application-default print-access-token) && " + cmd
}

// EntityReader is the narrow slice of icg.Store TerraformStepRenderer needs
// (ISP) — satisfied structurally by icg.Store, no wider dependency pulled in.
type EntityReader interface {
	GetEntity(ctx context.Context, workspaceID, id string) (icg.Entity, error)
}

type bucketMeta struct {
	Location     string `json:"location"`
	StorageClass string `json:"storage_class"`
}

type serviceAccountMeta struct {
	DisplayName string `json:"display_name"`
}

type iamBindingMeta struct {
	ResourceType string `json:"resource_type"` // bucket | service_account | project
	Resource     string `json:"resource"`
	Role         string `json:"role"`
	Member       string `json:"member"`
}

type pubsubSubscriptionMeta struct {
	Topic string `json:"topic"`
}

// TerraformStepRenderer is the real PlanStepRenderer (CD-ICG-TERRAFORM-STEP-RENDERER):
// resolves plan.EntityRefs into icg.Entity and renders idempotent
// (describe || create), human-executed gcloud steps per EntityType. Named
// after the epic's original working title; it renders gcloud CLI commands,
// not HCL — internal/domain/terraform already owns structured Terraform
// config for the iac.* tools, a separate concern this card does not touch.
type TerraformStepRenderer struct {
	entities EntityReader
}

// NewTerraformStepRenderer wires the renderer.
func NewTerraformStepRenderer(entities EntityReader) *TerraformStepRenderer {
	return &TerraformStepRenderer{entities: entities}
}

// Render implements PlanStepRenderer.
func (r *TerraformStepRenderer) Render(ctx context.Context, plan icg.ExecutionPlan) ([]runbook.Step, error) {
	var steps []runbook.Step
	for _, ref := range plan.EntityRefs {
		e, err := r.entities.GetEntity(ctx, plan.WorkspaceID, ref)
		if err != nil {
			return nil, fmt.Errorf("terraform step renderer: get entity %s: %w", ref, err)
		}
		entitySteps, err := r.renderEntity(e)
		if err != nil {
			return nil, err
		}
		steps = append(steps, entitySteps...)
	}
	for i := range steps {
		steps[i].Index = i
	}
	return steps, nil
}

func (r *TerraformStepRenderer) renderEntity(e icg.Entity) ([]runbook.Step, error) {
	if !identRe.MatchString(e.Name) {
		return nil, fmt.Errorf("%w: entity %s name %q", errBadIdentifier, e.ID, e.Name)
	}
	switch e.TypeID {
	case "bucket":
		return r.renderBucket(e)
	case "service_account":
		return r.renderServiceAccount(e)
	case "iam_binding":
		return r.renderIAMBinding(e)
	case "pubsub_subscription":
		return r.renderPubsubSubscription(e)
	default:
		return nil, fmt.Errorf("%w: %s", ErrUnsupportedEntityType, e.TypeID)
	}
}

func (r *TerraformStepRenderer) renderBucket(e icg.Entity) ([]runbook.Step, error) {
	var meta bucketMeta
	if err := unmarshalMeta(e, &meta); err != nil {
		return nil, err
	}
	if !identRe.MatchString(meta.Location) {
		return nil, fmt.Errorf("%w: bucket %s location %q", errBadIdentifier, e.ID, meta.Location)
	}
	storageClass := meta.StorageClass
	if storageClass == "" {
		storageClass = "STANDARD"
	}
	if !identRe.MatchString(storageClass) {
		return nil, fmt.Errorf("%w: bucket %s storage_class %q", errBadIdentifier, e.ID, storageClass)
	}
	cmd := fmt.Sprintf(
		"gcloud storage buckets describe gs://%s --project={{project}} >/dev/null 2>&1 || "+
			"gcloud storage buckets create gs://%s --location=%s --default-storage-class=%s --project={{project}}",
		e.Name, e.Name, meta.Location, storageClass)
	return []runbook.Step{{
		Description: fmt.Sprintf("Provisiona o bucket %s (idempotente)", e.Name),
		Command:     withCredentialPreamble(cmd),
		Target:      runbook.TargetLocal,
		TimeoutSec:  300,
	}}, nil
}

func (r *TerraformStepRenderer) renderServiceAccount(e icg.Entity) ([]runbook.Step, error) {
	var meta serviceAccountMeta
	if err := unmarshalMeta(e, &meta); err != nil {
		return nil, err
	}
	displayName := meta.DisplayName
	if displayName == "" {
		displayName = e.Name
	}
	cmd := fmt.Sprintf(
		"gcloud iam service-accounts describe %s@{{project}}.iam.gserviceaccount.com --project={{project}} >/dev/null 2>&1 || "+
			"gcloud iam service-accounts create %s --display-name=%s --project={{project}}",
		e.Name, e.Name, shellQuote(displayName))
	return []runbook.Step{{
		Description: fmt.Sprintf("Provisiona a service account %s (idempotente)", e.Name),
		Command:     withCredentialPreamble(cmd),
		Target:      runbook.TargetLocal,
		TimeoutSec:  300,
	}}, nil
}

// renderIAMBinding requires an explicit resource_type in Metadata (bucket |
// service_account | project) — each binds through a different gcloud
// subcommand; inferring it from ParentID would guess at a convention no
// other part of ICG defines yet.
func (r *TerraformStepRenderer) renderIAMBinding(e icg.Entity) ([]runbook.Step, error) {
	var meta iamBindingMeta
	if err := unmarshalMeta(e, &meta); err != nil {
		return nil, err
	}
	if !resourceTypeRe.MatchString(meta.ResourceType) {
		return nil, fmt.Errorf("%w: iam_binding %s resource_type %q (esperado bucket|service_account|project)", errBadIdentifier, e.ID, meta.ResourceType)
	}
	if !identRe.MatchString(meta.Resource) {
		return nil, fmt.Errorf("%w: iam_binding %s resource %q", errBadIdentifier, e.ID, meta.Resource)
	}
	if !roleRe.MatchString(meta.Role) {
		return nil, fmt.Errorf("%w: iam_binding %s role %q", errBadIdentifier, e.ID, meta.Role)
	}
	if !memberRe.MatchString(meta.Member) {
		return nil, fmt.Errorf("%w: iam_binding %s member %q", errBadIdentifier, e.ID, meta.Member)
	}

	var bindCmd string
	switch meta.ResourceType {
	case "bucket":
		bindCmd = fmt.Sprintf("gcloud storage buckets add-iam-policy-binding gs://%s --member=%s --role=%s --project={{project}}",
			meta.Resource, meta.Member, meta.Role)
	case "service_account":
		bindCmd = fmt.Sprintf("gcloud iam service-accounts add-iam-policy-binding %s@{{project}}.iam.gserviceaccount.com --member=%s --role=%s --project={{project}}",
			meta.Resource, meta.Member, meta.Role)
	case "project":
		bindCmd = fmt.Sprintf("gcloud projects add-iam-policy-binding {{project}} --member=%s --role=%s", meta.Member, meta.Role)
	}
	return []runbook.Step{{
		Description: fmt.Sprintf("Aplica o IAM binding %s (idempotente — add-iam-policy-binding é natively idempotente)", e.Name),
		Command:     withCredentialPreamble(bindCmd),
		Target:      runbook.TargetLocal,
		TimeoutSec:  300,
	}}, nil
}

func (r *TerraformStepRenderer) renderPubsubSubscription(e icg.Entity) ([]runbook.Step, error) {
	var meta pubsubSubscriptionMeta
	if err := unmarshalMeta(e, &meta); err != nil {
		return nil, err
	}
	if !identRe.MatchString(meta.Topic) {
		return nil, fmt.Errorf("%w: pubsub_subscription %s topic %q", errBadIdentifier, e.ID, meta.Topic)
	}
	cmd := fmt.Sprintf(
		"gcloud pubsub subscriptions describe %s --project={{project}} >/dev/null 2>&1 || "+
			"gcloud pubsub subscriptions create %s --topic=%s --project={{project}}",
		e.Name, e.Name, meta.Topic)
	return []runbook.Step{{
		Description: fmt.Sprintf("Provisiona a subscription %s (idempotente)", e.Name),
		Command:     withCredentialPreamble(cmd),
		Target:      runbook.TargetLocal,
		TimeoutSec:  300,
	}}, nil
}

func unmarshalMeta(e icg.Entity, out any) error {
	if len(e.Metadata) == 0 {
		return nil
	}
	if err := json.Unmarshal(e.Metadata, out); err != nil {
		return fmt.Errorf("icgapp: entity %s metadata: %w", e.ID, err)
	}
	return nil
}
