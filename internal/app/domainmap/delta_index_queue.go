package dmapp

import (
	"slices"
	"strings"
	"sync"
	"time"
)

// DeltaChangeKind classifies what triggered an incremental RAG reindex.
type DeltaChangeKind string

const (
	DeltaChangeFile     DeltaChangeKind = "file"
	DeltaChangeSymbol   DeltaChangeKind = "symbol"
	DeltaChangeOntology DeltaChangeKind = "ontology"
)

// DeltaEvent announces one changed file, symbol, or ontology node in a workspace.
type DeltaEvent struct {
	WorkspaceID string
	Kind        DeltaChangeKind
	Key         string
	At          time.Time
}

// DeltaBatch is a coalesced, sorted snapshot claimed by a DeltaRAGWorker.
type DeltaBatch struct {
	WorkspaceID string
	Epoch       uint64
	Files       []string
	Symbols     []string
	OntologyIDs []string
	ClaimedAt   time.Time
}

// DeltaQueueStatus exposes live incremental indexing lag and health for a workspace.
type DeltaQueueStatus struct {
	WorkspaceID      string     `json:"workspace_id"`
	PendingFiles     int        `json:"pending_files"`
	PendingSymbols   int        `json:"pending_symbols"`
	PendingOntology  int        `json:"pending_ontology"`
	InFlight         bool       `json:"in_flight"`
	LatestEpoch      uint64     `json:"latest_epoch"`
	IndexedEpoch     uint64     `json:"indexed_epoch"`
	LagMillis        int64      `json:"lag_millis"`
	ProcessedBatches uint64     `json:"processed_batches"`
	LastIndexedAt    *time.Time `json:"last_indexed_at,omitempty"`
	LastError        string     `json:"last_error,omitempty"`
}

// DeltaQueueTraceSnap captures a state snapshot after a queue action for Spock trace checks.
type DeltaQueueTraceSnap struct {
	Action        string
	WorkspaceID   string
	Pending       bool
	InFlight      bool
	LatestEpoch   uint64
	InFlightEpoch uint64
	IndexedEpoch  uint64
}

// DeltaNotifier is the minimal enqueue port used by AnalyzeService and ontology hooks.
type DeltaNotifier interface {
	Enqueue(evt DeltaEvent)
}

type wsDeltaState struct {
	files            map[string]struct{}
	symbols          map[string]struct{}
	ontologyIDs      map[string]struct{}
	epoch            uint64
	indexedEpoch     uint64
	inFlight         bool
	inFlightEpoch    uint64
	inFlightBatch    DeltaBatch
	oldestEvent      time.Time
	lastUpdated      time.Time
	lastIndexedAt    *time.Time
	processedBatches uint64
	lastError        string
}

func newWSDeltaState() *wsDeltaState {
	return &wsDeltaState{
		files:       make(map[string]struct{}),
		symbols:     make(map[string]struct{}),
		ontologyIDs: make(map[string]struct{}),
	}
}

func (st *wsDeltaState) pendingCount() int {
	return len(st.files) + len(st.symbols) + len(st.ontologyIDs)
}

// DeltaIndexQueue coalesces bursts of file, symbol, and ontology change events
// per workspace so DeltaRAGWorker reindexes only affected records immediately.
type DeltaIndexQueue struct {
	mu      sync.Mutex
	byWS    map[string]*wsDeltaState
	notify  chan struct{}
	onTrace func(DeltaQueueTraceSnap)
}

// NewDeltaIndexQueue creates an empty DeltaIndexQueue.
func NewDeltaIndexQueue() *DeltaIndexQueue {
	return &DeltaIndexQueue{
		byWS:   make(map[string]*wsDeltaState),
		notify: make(chan struct{}, 1),
	}
}

// SetTraceHook attaches an optional callback invoked after every state transition.
func (q *DeltaIndexQueue) SetTraceHook(fn func(DeltaQueueTraceSnap)) {
	q.mu.Lock()
	q.onTrace = fn
	q.mu.Unlock()
}

// Notify returns a channel signaled whenever new delta events are enqueued.
func (q *DeltaIndexQueue) Notify() <-chan struct{} { return q.notify }

// Enqueue merges evt into its workspace's pending set and advances epoch.
func (q *DeltaIndexQueue) Enqueue(evt DeltaEvent) {
	ws := strings.TrimSpace(evt.WorkspaceID)
	key := strings.TrimSpace(evt.Key)
	if ws == "" || key == "" {
		return
	}
	at := evt.At
	if at.IsZero() {
		at = time.Now().UTC()
	}

	q.mu.Lock()
	st := q.byWS[ws]
	if st == nil {
		st = newWSDeltaState()
		q.byWS[ws] = st
	}
	switch evt.Kind {
	case DeltaChangeFile:
		st.files[key] = struct{}{}
	case DeltaChangeSymbol:
		st.symbols[key] = struct{}{}
	case DeltaChangeOntology:
		st.ontologyIDs[key] = struct{}{}
	default:
		q.mu.Unlock()
		return
	}
	st.epoch++
	if st.oldestEvent.IsZero() {
		st.oldestEvent = at
	}
	st.lastUpdated = at
	snap := q.snapLocked("Enqueue", ws, st)
	trace := q.onTrace
	q.mu.Unlock()

	if trace != nil {
		trace(snap)
	}
	select {
	case q.notify <- struct{}{}:
	default:
	}
}

// ClaimNext selects the oldest ready non-in-flight workspace whose debounce or
// maxWait window has elapsed, snapshots its pending keys, and marks it in-flight.
func (q *DeltaIndexQueue) ClaimNext(now time.Time, debounce, maxWait time.Duration) (DeltaBatch, bool) {
	q.mu.Lock()
	var (
		pickWS string
		pickSt *wsDeltaState
	)
	for ws, st := range q.byWS {
		if st.inFlight || st.pendingCount() == 0 {
			continue
		}
		ready := now.Sub(st.lastUpdated) >= debounce || now.Sub(st.oldestEvent) >= maxWait
		if !ready {
			continue
		}
		if pickSt == nil || st.oldestEvent.Before(pickSt.oldestEvent) || (st.oldestEvent.Equal(pickSt.oldestEvent) && ws < pickWS) {
			pickWS, pickSt = ws, st
		}
	}
	if pickSt == nil {
		q.mu.Unlock()
		return DeltaBatch{}, false
	}

	batch := DeltaBatch{
		WorkspaceID: pickWS,
		Epoch:       pickSt.epoch,
		Files:       sortedDeltaKeys(pickSt.files),
		Symbols:     sortedDeltaKeys(pickSt.symbols),
		OntologyIDs: sortedDeltaKeys(pickSt.ontologyIDs),
		ClaimedAt:   now,
	}
	clear(pickSt.files)
	clear(pickSt.symbols)
	clear(pickSt.ontologyIDs)
	pickSt.oldestEvent = time.Time{}
	pickSt.inFlight = true
	pickSt.inFlightEpoch = batch.Epoch
	pickSt.inFlightBatch = batch
	snap := q.snapLocked("ClaimNext", pickWS, pickSt)
	trace := q.onTrace
	q.mu.Unlock()

	if trace != nil {
		trace(snap)
	}
	return batch, true
}

// Ack completes an in-flight batch for workspaceID.
// On success, indexedEpoch advances without clearing events enqueued concurrently.
// On error, the failed batch keys are re-merged into pending sets so no update is lost.
func (q *DeltaIndexQueue) Ack(workspaceID string, epoch uint64, finishedAt time.Time, err error) {
	q.mu.Lock()
	st := q.byWS[workspaceID]
	if st == nil || !st.inFlight {
		q.mu.Unlock()
		return
	}
	failed := st.inFlightBatch
	st.inFlight = false
	st.inFlightBatch = DeltaBatch{}
	st.inFlightEpoch = 0

	var action string
	if err != nil {
		action = "AckError"
		st.lastError = err.Error()
		for _, f := range failed.Files {
			st.files[f] = struct{}{}
		}
		for _, s := range failed.Symbols {
			st.symbols[s] = struct{}{}
		}
		for _, o := range failed.OntologyIDs {
			st.ontologyIDs[o] = struct{}{}
		}
		if st.oldestEvent.IsZero() && st.pendingCount() > 0 {
			st.oldestEvent = failed.ClaimedAt
		}
		if st.lastUpdated.IsZero() {
			st.lastUpdated = finishedAt
		}
	} else {
		action = "AckSuccess"
		if epoch > st.indexedEpoch {
			st.indexedEpoch = epoch
		}
		st.processedBatches++
		st.lastError = ""
		t := finishedAt
		st.lastIndexedAt = &t
	}
	snap := q.snapLocked(action, workspaceID, st)
	trace := q.onTrace
	q.mu.Unlock()

	if trace != nil {
		trace(snap)
	}
	if err != nil {
		select {
		case q.notify <- struct{}{}:
		default:
		}
	}
}

// Status returns the live queue status and lag in milliseconds for workspaceID.
func (q *DeltaIndexQueue) Status(workspaceID string) DeltaQueueStatus {
	q.mu.Lock()
	defer q.mu.Unlock()
	st := q.byWS[workspaceID]
	if st == nil {
		return DeltaQueueStatus{WorkspaceID: workspaceID}
	}
	var lag int64
	if st.pendingCount() > 0 && !st.oldestEvent.IsZero() {
		lag = max(time.Since(st.oldestEvent).Milliseconds(), 0)
	}
	var lastAt *time.Time
	if st.lastIndexedAt != nil {
		t := *st.lastIndexedAt
		lastAt = &t
	}
	return DeltaQueueStatus{
		WorkspaceID:      workspaceID,
		PendingFiles:     len(st.files),
		PendingSymbols:   len(st.symbols),
		PendingOntology:  len(st.ontologyIDs),
		InFlight:         st.inFlight,
		LatestEpoch:      st.epoch,
		IndexedEpoch:     st.indexedEpoch,
		LagMillis:        lag,
		ProcessedBatches: st.processedBatches,
		LastIndexedAt:    lastAt,
		LastError:        st.lastError,
	}
}

func (q *DeltaIndexQueue) snapLocked(action, ws string, st *wsDeltaState) DeltaQueueTraceSnap {
	return DeltaQueueTraceSnap{
		Action:        action,
		WorkspaceID:   ws,
		Pending:       st.pendingCount() > 0,
		InFlight:      st.inFlight,
		LatestEpoch:   st.epoch,
		InFlightEpoch: st.inFlightEpoch,
		IndexedEpoch:  st.indexedEpoch,
	}
}

func sortedDeltaKeys(m map[string]struct{}) []string {
	if len(m) == 0 {
		return nil
	}
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}
