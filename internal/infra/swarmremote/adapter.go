package swarmremote

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	rbacapp "github.com/samuraisatoshi/ukar/internal/app/rbac"
	swarmapp "github.com/samuraisatoshi/ukar/internal/app/swarm"
	"github.com/samuraisatoshi/ukar/internal/domain/swarm"
)

const defaultPollInterval = 200 * time.Millisecond

// TokenIssuer abstracts scoped bot token issuance and atomic revocation.
type TokenIssuer interface {
	Issue(req rbacapp.IssueBotTokenRequest) (rbacapp.IssuedBotToken, error)
	RevokeWorker(workerID string) int
}

// Config configures RemoteWorkerSessions.
type Config struct {
	Client         CloudClient
	Tokens         TokenIssuer
	Emitter        swarm.SwarmEmitter
	GatewayURL     string
	WorkspaceID    string
	WorkerContract string
	PollInterval   time.Duration
}

type remoteSession struct {
	tag        swarmapp.SessionTag
	dir        string
	branch     string
	model      string
	cardTaskID string
	env        map[string]string
}

// RemoteWorkerSessions implements swarmapp.WorkerSessions for Grok Cloud remote bots.
type RemoteWorkerSessions struct {
	cfg      Config
	mu       sync.Mutex
	pending  map[string]*remoteSession
	byID     map[string]*remoteSession
	seq      int
}

var _ swarmapp.WorkerSessions = (*RemoteWorkerSessions)(nil)

// NewRemoteWorkerSessions builds a RemoteWorkerSessions adapter.
func NewRemoteWorkerSessions(cfg Config) *RemoteWorkerSessions {
	if cfg.PollInterval <= 0 {
		cfg.PollInterval = defaultPollInterval
	}
	return &RemoteWorkerSessions{
		cfg:     cfg,
		pending: make(map[string]*remoteSession),
		byID:    make(map[string]*remoteSession),
	}
}

func (r *RemoteWorkerSessions) Create(_ context.Context, req swarmapp.OpenSessionRequest) (string, error) {
	if r.cfg.Client == nil {
		return "", fmt.Errorf("swarmremote: cloud client not configured")
	}
	rawBranch := ""
	cardTaskID := ""
	if req.Env != nil {
		rawBranch = req.Env["UKAR_BRANCH"]
		cardTaskID = req.Env["UKAR_CARD_TASK_ID"]
	}
	branch, err := validateIsolatedBranch(rawBranch, req.Tag.RunID, req.Tag.WorkerID)
	if err != nil {
		return "", err
	}
	r.mu.Lock()
	r.seq++
	handle := fmt.Sprintf("rem-pending-%d", r.seq)
	r.pending[handle] = &remoteSession{
		tag:        req.Tag,
		dir:        req.Directory,
		branch:     branch,
		model:      req.ModelID,
		cardTaskID: cardTaskID,
		env:        req.Env,
	}
	r.mu.Unlock()
	return handle, nil
}

func (r *RemoteWorkerSessions) Prompt(ctx context.Context, runID, sessionID, text string) (int64, error) {
	r.mu.Lock()
	ps, ok := r.pending[sessionID]
	if ok {
		delete(r.pending, sessionID)
	}
	r.mu.Unlock()
	if !ok {
		return 0, fmt.Errorf("swarmremote: unknown pending session %q", sessionID)
	}

	env := make(map[string]string, len(ps.env)+4)
	for k, v := range ps.env {
		env[k] = v
	}
	if r.cfg.Tokens != nil {
		issued, err := r.cfg.Tokens.Issue(rbacapp.IssueBotTokenRequest{
			WorkspaceID: r.cfg.WorkspaceID,
			WorkerID:    ps.tag.WorkerID,
			RunID:       runID,
			CardTaskID:  ps.cardTaskID,
		})
		if err != nil {
			return 0, fmt.Errorf("swarmremote: issue scoped token: %w", err)
		}
		env["UKAR_BOT_TOKEN"] = issued.RawToken
	}
	env["UKAR_BRANCH"] = ps.branch
	if r.cfg.GatewayURL != "" {
		env["UKAR_GATEWAY_URL"] = r.cfg.GatewayURL
	}
	if r.cfg.WorkerContract != "" && !strings.Contains(text, r.cfg.WorkerContract) {
		text = r.cfg.WorkerContract + "\n\n" + text
	}

	remoteID, err := r.cfg.Client.Dispatch(ctx, DispatchRequest{
		Title:  ps.tag.Title(),
		Branch: ps.branch,
		Prompt: text,
		Model:  ps.model,
		Dir:    ps.dir,
		Env:    env,
	})
	if err != nil {
		if r.cfg.Tokens != nil {
			r.cfg.Tokens.RevokeWorker(ps.tag.WorkerID)
		}
		return 0, err
	}

	r.mu.Lock()
	r.byID[sessionID] = ps
	r.byID[remoteID] = ps
	r.mu.Unlock()
	return time.Now().UnixMilli(), nil
}

func (r *RemoteWorkerSessions) Await(ctx context.Context, runID, sessionID string, _ int64) (swarmapp.SessionEnd, error) {
	ps := r.lookup(sessionID)
	workerID := sessionID
	if ps != nil {
		workerID = ps.tag.WorkerID
	}
	defer r.revokeWorker(workerID)

	ticker := time.NewTicker(r.cfg.PollInterval)
	defer ticker.Stop()
	lastSeen := 0
	for {
		st, err := r.cfg.Client.Status(ctx, sessionID)
		if err != nil {
			return swarmapp.SessionEnd{}, err
		}
		if lines, terr := r.cfg.Client.Transcript(ctx, sessionID); terr == nil && len(lines) > lastSeen {
			for _, line := range lines[lastSeen:] {
				r.emitProgress(ctx, runID, workerID, line)
			}
			lastSeen = len(lines)
		}
		if st.PRURL != "" {
			r.emitProgress(ctx, runID, workerID, "PR: "+st.PRURL)
		}
		switch strings.ToLower(st.State) {
		case swarmapp.OutcomeSucceeded, "completed", "done":
			return swarmapp.SessionEnd{Outcome: swarmapp.OutcomeSucceeded}, nil
		case swarmapp.OutcomeFailed, "error":
			return swarmapp.SessionEnd{Outcome: swarmapp.OutcomeFailed, ErrType: st.ErrType, ErrMessage: st.Message}, nil
		case swarmapp.OutcomeInterrupted, "cancelled", "canceled", "aborted":
			return swarmapp.SessionEnd{Outcome: swarmapp.OutcomeInterrupted}, nil
		}
		select {
		case <-ctx.Done():
			return swarmapp.SessionEnd{}, ctx.Err()
		case <-ticker.C:
		}
	}
}

func (r *RemoteWorkerSessions) Abort(ctx context.Context, _, sessionID string) error {
	if ps := r.lookup(sessionID); ps != nil {
		r.revokeWorker(ps.tag.WorkerID)
	}
	return r.cfg.Client.Abort(ctx, sessionID)
}

func (r *RemoteWorkerSessions) Delete(_ context.Context, _, sessionID string) error {
	r.mu.Lock()
	ps, ok := r.byID[sessionID]
	delete(r.byID, sessionID)
	delete(r.pending, sessionID)
	r.mu.Unlock()
	if ok && ps != nil {
		r.revokeWorker(ps.tag.WorkerID)
	}
	return nil
}

func (r *RemoteWorkerSessions) Find(ctx context.Context, _ string, tag swarmapp.SessionTag) ([]string, error) {
	list, err := r.cfg.Client.List(ctx)
	if err != nil {
		return nil, err
	}
	want := tag.Title()
	var ids []string
	for _, s := range list {
		if s.Title == want {
			ids = append(ids, s.ID)
		}
	}
	return ids, nil
}

func (r *RemoteWorkerSessions) lookup(id string) *remoteSession {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.byID[id]
}

func (r *RemoteWorkerSessions) revokeWorker(workerID string) {
	if r.cfg.Tokens != nil {
		r.cfg.Tokens.RevokeWorker(workerID)
	}
}

func (r *RemoteWorkerSessions) emitProgress(ctx context.Context, runID, workerID, tail string) {
	if r.cfg.Emitter == nil || tail == "" {
		return
	}
	wid, err := swarm.NewWorkerID(workerID)
	if err != nil {
		return
	}
	_ = r.cfg.Emitter.Emit(ctx, swarm.SwarmEvent{
		ID:       fmt.Sprintf("rem-%s-%d", workerID, time.Now().UnixNano()),
		WorkerID: wid,
		RunID:    runID,
		At:       time.Now().UnixMilli(),
		Kind:     swarm.EventWorkerProgressed,
		Activity: swarm.NewWorkerActivity(tail, time.Now().UnixMilli()),
	})
}
