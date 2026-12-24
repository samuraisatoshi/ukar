package broker

import (
	"context"
	"errors"
	"sync"
	"time"

	domain "github.com/samuraisatoshi/ukar/internal/domain/broker"
)


var ErrTopicMismatch = errors.New("broker: replay target topic does not match DLQ entry's original topic")

// ReplayFilter controls which DLQ entries are replayed.
type ReplayFilter struct {
	mode        replayMode
	ids         map[string]bool
	afterTS     time.Time
}

type replayMode int

const (
	replayAll replayMode = iota
	replayByIDs
	replayAfterTimestamp
)

// AllMessages returns a filter that replays every DLQ entry for the topic.
func AllMessages() ReplayFilter { return ReplayFilter{mode: replayAll} }

// ByIDs returns a filter that only replays entries whose DeadLetter ID is in ids.
func ByIDs(ids []string) ReplayFilter {
	m := make(map[string]bool, len(ids))
	for _, id := range ids {
		m[id] = true
	}
	return ReplayFilter{mode: replayByIDs, ids: m}
}

// AfterTimestamp returns a filter that replays entries created after ts.
func AfterTimestamp(ts time.Time) ReplayFilter {
	return ReplayFilter{mode: replayAfterTimestamp, afterTS: ts}
}

func (f ReplayFilter) matches(dl *domain.DeadLetter) bool {
	switch f.mode {
	case replayByIDs:
		return f.ids[dl.ID()]
	case replayAfterTimestamp:
		return dl.CreatedAt().After(f.afterTS)
	default:
		return true
	}
}

// publisher is the minimal interface ReplayService needs from BrokerEngine.
type publisher interface {
	Publish(msg domain.Message) error
}

// ReplayService republishes DLQ entries back to their original topic.
// Only callers with SubscriberRole admin may invoke replay (enforced at the HTTP layer;
// the service itself accepts a pre-validated role).
type ReplayService struct {
	mu       sync.Mutex
	dlq      DLQRepo
	engine   publisher
	clock    domain.Clock
	replayed map[string]bool // tracks IDs acked in this service instance
}

// NewReplayService constructs a ReplayService.
func NewReplayService(dlq DLQRepo, engine publisher, clock domain.Clock) *ReplayService {
	return &ReplayService{
		dlq:      dlq,
		engine:   engine,
		clock:    clock,
		replayed: make(map[string]bool),
	}
}


// ReplayResult summarises the outcome of a replay operation.
type ReplayResult struct {
	Replayed int
	Skipped  int
	Errors   []string
}

// DLQReplay fetches entries for dlqTopicID matching filter and republishes each
// to its original topic. The replayed message gets RetryCount reset to 0 and
// header "X-Replay" set to "true".
//
// dlqTopicID must end in ".dlq" — the original topicID is derived by stripping
// the suffix. Returns ErrTopicMismatch if any entry's embedded message has a
// different topic.
func (rs *ReplayService) DLQReplay(_ context.Context, dlqTopicID string, filter ReplayFilter) (ReplayResult, error) {
	rs.mu.Lock()
	defer rs.mu.Unlock()

	entries, err := rs.dlq.List(dlqTopicID)
	if err != nil {
		return ReplayResult{}, err
	}

	var result ReplayResult
	for _, dl := range entries {
		if !filter.matches(dl) {
			result.Skipped++
			continue
		}

		original := dl.Message()
		expectedDLQ := original.TopicName() + ".dlq"
		if expectedDLQ != dlqTopicID {
			return result, ErrTopicMismatch
		}

		replayMsg, buildErr := rs.buildReplayMessage(original)
		if buildErr != nil {
			result.Errors = append(result.Errors, buildErr.Error())
			result.Skipped++
			continue
		}

		if pubErr := rs.engine.Publish(replayMsg); pubErr != nil {
			result.Errors = append(result.Errors, pubErr.Error())
			result.Skipped++
			continue
		}

		rs.replayed[dl.ID()] = true
		result.Replayed++
	}
	return result, nil
}

// DLQClear removes DLQ entries that were successfully replayed (Ack'd).
// Entries not yet replayed (or not in the filter) are preserved.
func (rs *ReplayService) DLQClear(dlqTopicID string) (int, error) {
	rs.mu.Lock()
	defer rs.mu.Unlock()

	entries, err := rs.dlq.List(dlqTopicID)
	if err != nil {
		return 0, err
	}
	cleared := 0
	for _, dl := range entries {
		if rs.replayed[dl.ID()] {
			if delErr := rs.dlq.Delete(dl.ID()); delErr == nil {
				cleared++
				delete(rs.replayed, dl.ID())
			}
		}
	}
	return cleared, nil
}


// buildReplayMessage constructs a new Message from the original with:
//   - RetryCount reset (Seq reused, which represents position not retry count)
//   - Header "X-Replay" = "true" added
func (rs *ReplayService) buildReplayMessage(original domain.Message) (domain.Message, error) {
	headers := original.Headers()
	if headers == nil {
		headers = make(map[string]string)
	}
	headers["X-Replay"] = "true"

	return domain.NewMessage(
		original.ID()+".replay",
		original.TopicName(),
		original.Payload(),
		headers,
		original.Seq(),
		rs.clock.Now(),
	)
}
