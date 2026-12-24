package swarmacp

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	swarmapp "github.com/samuraisatoshi/ukar/internal/app/swarm"
	"github.com/samuraisatoshi/ukar/internal/domain/swarm"
)

const (
	defaultSandbox      = "workspace-write"
	defaultMaxTurns     = 40
	defaultPollInterval = 150 * time.Millisecond
)

// WorkerSessionsConfig configures the ACP WorkerSessions adapter.
type WorkerSessionsConfig struct {
	Supervisor     *Supervisor
	Emitter        swarm.SwarmEmitter
	MCPServers     []MCPServerSpec
	CoreURL        string
	WorkspaceID    string
	DefaultSandbox string
	DefaultTurns   int
	PollInterval   time.Duration
	WorkerContract string
}

// WorkerSessions implements swarmapp.WorkerSessions over ACP JSON-RPC 2.0.
type WorkerSessions struct {
	cfg     WorkerSessionsConfig
	mu      sync.Mutex
	clients map[string]*Client
	workers map[string]string // sessionID -> workerID
}

var _ swarmapp.WorkerSessions = (*WorkerSessions)(nil)

// NewWorkerSessions constructs an ACP WorkerSessions adapter.
func NewWorkerSessions(cfg WorkerSessionsConfig) *WorkerSessions {
	if cfg.DefaultSandbox == "" {
		cfg.DefaultSandbox = defaultSandbox
	}
	if cfg.DefaultTurns <= 0 {
		cfg.DefaultTurns = defaultMaxTurns
	}
	if cfg.PollInterval <= 0 {
		cfg.PollInterval = defaultPollInterval
	}
	return &WorkerSessions{
		cfg:     cfg,
		clients: make(map[string]*Client),
		workers: make(map[string]string),
	}
}

func (w *WorkerSessions) clientFor(runID string) (*Client, error) {
	w.mu.Lock()
	if c, ok := w.clients[runID]; ok {
		w.mu.Unlock()
		return c, nil
	}
	w.mu.Unlock()

	ep, ok := w.cfg.Supervisor.Endpoint(runID)
	if !ok {
		return nil, fmt.Errorf("swarmacp: no backend endpoint for run %q", runID)
	}
	var c *Client
	if ep.Transport == TransportStdio {
		r, wr, ok := w.cfg.Supervisor.Stdio(runID)
		if !ok {
			return nil, fmt.Errorf("swarmacp: stdio pipes missing for run %q", runID)
		}
		c = NewStdioClient(r, wr)
	} else {
		c = NewHTTPClient(ep.URL, ep.Token)
	}
	w.mu.Lock()
	w.clients[runID] = c
	w.mu.Unlock()
	return c, nil
}

func (w *WorkerSessions) Create(ctx context.Context, req swarmapp.OpenSessionRequest) (string, error) {
	cli, err := w.clientFor(req.Tag.RunID)
	if err != nil {
		return "", err
	}
	sandbox := strings.TrimSpace(req.Sandbox)
	if sandbox == "" {
		sandbox = w.cfg.DefaultSandbox
	}
	maxTurns := req.MaxTurns
	if maxTurns <= 0 {
		maxTurns = w.cfg.DefaultTurns
	}
	headers := map[string]string{
		"X-Ukar-Worker-ID": req.Tag.WorkerID,
		"X-Ukar-Run-ID":    req.Tag.RunID,
	}
	if w.cfg.WorkspaceID != "" {
		headers["X-Ukar-Workspace"] = w.cfg.WorkspaceID
	}
	servers := w.scopedServers(req.Tag, req.Env)
	sid, err := cli.NewSession(ctx, NewSessionParams{
		Cwd:        req.Directory,
		Title:      req.Tag.Title(),
		MCPServers: servers,
		Sandbox:    sandbox,
		MaxTurns:   maxTurns,
		Headers:    headers,
	})
	if err != nil {
		return "", err
	}
	w.mu.Lock()
	w.workers[sid] = req.Tag.WorkerID
	w.mu.Unlock()
	return sid, nil
}

func (w *WorkerSessions) Prompt(ctx context.Context, runID, sessionID, text string) (int64, error) {
	cli, err := w.clientFor(runID)
	if err != nil {
		return 0, err
	}
	if w.cfg.WorkerContract != "" && !strings.Contains(text, w.cfg.WorkerContract) {
		text = w.cfg.WorkerContract + "\n\n" + text
	}
	return cli.Prompt(ctx, sessionID, text)
}

func (w *WorkerSessions) Await(ctx context.Context, runID, sessionID string, _ int64) (swarmapp.SessionEnd, error) {
	cli, err := w.clientFor(runID)
	if err != nil {
		return swarmapp.SessionEnd{}, err
	}
	ticker := time.NewTicker(w.cfg.PollInterval)
	defer ticker.Stop()
	lastProgress := ""
	for {
		st, err := cli.Status(ctx, sessionID)
		if err != nil {
			return swarmapp.SessionEnd{}, err
		}
		if st.Progress != "" && st.Progress != lastProgress {
			lastProgress = st.Progress
			w.emitProgress(ctx, runID, sessionID, st.Progress)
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

func (w *WorkerSessions) Abort(ctx context.Context, runID, sessionID string) error {
	cli, err := w.clientFor(runID)
	if err != nil {
		return err
	}
	return cli.Cancel(ctx, sessionID)
}

func (w *WorkerSessions) Delete(ctx context.Context, runID, sessionID string) error {
	cli, err := w.clientFor(runID)
	if err != nil {
		return err
	}
	err = cli.Delete(ctx, sessionID)
	w.mu.Lock()
	delete(w.workers, sessionID)
	w.mu.Unlock()
	return err
}

func (w *WorkerSessions) Find(ctx context.Context, runID string, tag swarmapp.SessionTag) ([]string, error) {
	cli, err := w.clientFor(runID)
	if err != nil {
		return nil, err
	}
	list, err := cli.ListSessions(ctx)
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

func (w *WorkerSessions) emitProgress(ctx context.Context, runID, sessionID, tail string) {
	if w.cfg.Emitter == nil {
		return
	}
	w.mu.Lock()
	widStr := w.workers[sessionID]
	w.mu.Unlock()
	if widStr == "" {
		widStr = sessionID
	}
	wid, err := swarm.NewWorkerID(widStr)
	if err != nil {
		return
	}
	_ = w.cfg.Emitter.Emit(ctx, swarm.SwarmEvent{
		ID:       fmt.Sprintf("acp-%s-%d", sessionID, time.Now().UnixNano()),
		WorkerID: wid,
		RunID:    runID,
		At:       time.Now().UnixMilli(),
		Kind:     swarm.EventWorkerProgressed,
		Activity: swarm.NewWorkerActivity(tail, time.Now().UnixMilli()),
	})
}

func (w *WorkerSessions) scopedServers(tag swarmapp.SessionTag, extraEnv map[string]string) []MCPServerSpec {
	out := make([]MCPServerSpec, 0, len(w.cfg.MCPServers))
	for _, srv := range w.cfg.MCPServers {
		if strings.TrimSpace(srv.URL) != "" {
			headers := make(map[string]string, len(srv.Headers)+3)
			for k, v := range srv.Headers {
				headers[k] = v
			}
			headers["X-Ukar-Worker-ID"] = tag.WorkerID
			headers["X-Ukar-Run-ID"] = tag.RunID
			if w.cfg.WorkspaceID != "" {
				headers["X-Ukar-Workspace"] = w.cfg.WorkspaceID
			}
			srvType := srv.Type
			if srvType == "" {
				srvType = "http"
			}
			out = append(out, MCPServerSpec{Name: srv.Name, Type: srvType, URL: srv.URL, Headers: headers})
			continue
		}
		env := make(map[string]string, len(srv.Env)+len(extraEnv)+4)
		for k, v := range srv.Env {
			env[k] = v
		}
		for k, v := range extraEnv {
			env[k] = v
		}
		if w.cfg.CoreURL != "" {
			env["UKAR_CORE_URL"] = w.cfg.CoreURL
		}
		env["X-Ukar-Worker-ID"] = tag.WorkerID
		env["X-Ukar-Run-ID"] = tag.RunID
		if w.cfg.WorkspaceID != "" {
			env["X-Ukar-Workspace"] = w.cfg.WorkspaceID
		}
		out = append(out, MCPServerSpec{Name: srv.Name, Command: srv.Command, Args: append([]string(nil), srv.Args...), Env: env})
	}
	return out
}
