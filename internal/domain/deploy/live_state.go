package deploy

import "fmt"

// live_state.go — the four end states of one manifest service in a live read
// (CD-DEPLOY-REVERSE-ENGINEER-RUNTIME-NAME).

// LiveState is the outcome of reading one service under its runtime name.
type LiveState string

const (
	// LiveStateRead: a Cloud Run Service exists and its config was read.
	LiveStateRead LiveState = "read"
	// LiveStateJobExistsNotRead: no Service, but a Cloud Run Job with the same
	// runtime name exists. Its config is not read.
	LiveStateJobExistsNotRead LiveState = "job-exists-not-read"
	// LiveStateNotFound: neither a Service nor a Job exists.
	LiveStateNotFound LiveState = "not-found"
	// LiveStateReadError: gcloud failed for another reason. The reader returns
	// an error (ErrProviderReadFailed); this state never shows in a success.
	LiveStateReadError LiveState = "read-error"
)

// SkipReasonNoGraphEntity is the reason for a service that was read but has no
// ICG service entity to annotate.
const SkipReasonNoGraphEntity = "service read, but no ICG service entity is registered for it"

// EffectiveState returns State, or derives it for readers that predate the
// field: Found gives read, otherwise not-found.
func (c LiveServiceConfig) EffectiveState() LiveState {
	if c.State != "" {
		return c.State
	}
	if c.Found {
		return LiveStateRead
	}
	return LiveStateNotFound
}

// SkipReason explains why a service in a non-read state is skipped.
func SkipReason(state LiveState, runtimeName string) string {
	switch state {
	case LiveStateJobExistsNotRead:
		return fmt.Sprintf("no Cloud Run service named %q; a Cloud Run job with this name exists and its config is not read", runtimeName)
	case LiveStateNotFound:
		return fmt.Sprintf("no Cloud Run service or job named %q", runtimeName)
	default:
		return fmt.Sprintf("state %q for runtime name %q", state, runtimeName)
	}
}
