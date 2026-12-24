package context

import (
	"context"
	"fmt"

	ctxdomain "github.com/samuraisatoshi/ukar/internal/domain/context"
	wsdomain "github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

type GitContextService struct {
	sessions   ctxdomain.SessionRepository
	workspaces wsdomain.WorkspaceRepository
	resolver   *wsdomain.WorkspaceResolver
}

func NewGitContextService(sessions ctxdomain.SessionRepository, workspaces wsdomain.WorkspaceRepository) *GitContextService {
	return &GitContextService{sessions: sessions, workspaces: workspaces, resolver: wsdomain.NewWorkspaceResolver(workspaces)}
}

func (s *GitContextService) SetGitContext(ctx context.Context, sessionID, workspaceID string) (ctxdomain.Session, error) {
	sess, err := s.sessions.FindByID(ctx, sessionID)
	if err != nil {
		return ctxdomain.Session{}, fmt.Errorf("git_context_service: find session id=%q: %w", sessionID, err)
	}
	if workspaceID != "" {
		ws, err := s.workspaces.FindByID(ctx, workspaceID)
		if err != nil || ws == nil {
			return ctxdomain.Session{}, fmt.Errorf("git_context_service: workspace not found id=%q", workspaceID)
		}
		if err := ws.ValidateGitConfig(); err != nil {
			return ctxdomain.Session{}, fmt.Errorf("git_context_service: %w", err)
		}
	}
	sess.GitWorkspaceID = workspaceID
	if err := s.sessions.Save(ctx, sess); err != nil {
		return ctxdomain.Session{}, fmt.Errorf("git_context_service: save id=%q: %w", sessionID, err)
	}
	return sess, nil
}


func (s *GitContextService) GetGitContext(ctx context.Context, sessionID string) (*wsdomain.Workspace, ctxdomain.Session, error) {
	sess, err := s.sessions.FindByID(ctx, sessionID)
	if err != nil {
		return nil, ctxdomain.Session{}, fmt.Errorf("git_context_service: find session id=%q: %w", sessionID, err)
	}
	if sess.GitWorkspaceID == "" {
		return nil, sess, nil
	}
	ws, err := s.workspaces.FindByID(ctx, sess.GitWorkspaceID)
	if err != nil {
		return nil, ctxdomain.Session{}, fmt.Errorf("git_context_service: find workspace id=%q: %w", sess.GitWorkspaceID, err)
	}
	return ws, sess, nil
}

func (s *GitContextService) ResolvePath(ctx context.Context, path, sessionGitWsID, cardWsID string, ragHits []wsdomain.RAGHit) (wsdomain.WorkspaceResolution, error) {
	hints := wsdomain.ResolveHints{SessionGitWorkspaceID: sessionGitWsID, CardWorkspaceID: cardWsID, RAGResults: ragHits}
	return s.resolver.ResolveWithScoring(ctx, path, hints)
}
