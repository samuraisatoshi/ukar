// Package usermodel is the application layer for EP-USER-MODEL-PORTABLE: it
// exposes the write path (Observe) and the conflict-resolution path
// (Reconcile) over the append-only internal/domain/usermodel domain.
package usermodel

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/samuraisatoshi/ukar/internal/domain/inference"
	"github.com/samuraisatoshi/ukar/internal/domain/usermodel"
)

// UserModelService is the application service for recording and reconciling
// user/workspace Observations.
type UserModelService struct {
	store usermodel.Store
	llm   inference.LocalInference

	// idGen/now are seams for tests; production code leaves them nil and
	// gets uuid.NewString/time.Now.
	idGen func() string
	now   func() time.Time
}

// NewUserModelService wires a UserModelService against store for persistence
// and llm for Reconcile's conflict resolution.
func NewUserModelService(store usermodel.Store, llm inference.LocalInference) *UserModelService {
	return &UserModelService{store: store, llm: llm}
}

func (s *UserModelService) genID() string {
	if s.idGen != nil {
		return s.idGen()
	}
	return uuid.NewString()
}

func (s *UserModelService) nowFn() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now().UTC()
}

// Observe records a single new Observation. It only ever appends — it never
// reconciles on its own, and never touches an existing row. Callers decide
// separately, and explicitly, when to call Reconcile for a topic.
func (s *UserModelService) Observe(
	ctx context.Context,
	hostID, workspaceID, topic string,
	obsType usermodel.ObservationType,
	claim, evidence string,
	confidence float64,
) (usermodel.Observation, error) {
	o := usermodel.Observation{
		ID:          s.genID(),
		WorkspaceID: workspaceID,
		HostID:      hostID,
		Type:        obsType,
		Topic:       topic,
		Claim:       claim,
		Evidence:    evidence,
		Confidence:  confidence,
		CreatedAt:   s.nowFn(),
	}
	if err := o.Validate(); err != nil {
		return usermodel.Observation{}, err
	}
	return s.store.Append(ctx, o)
}
