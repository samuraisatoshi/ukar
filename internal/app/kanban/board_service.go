package kbapp

import (
	"context"

	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	"github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

// ColumnView is a board column together with the cards currently in it.
type ColumnView struct {
	Status kanban.CardStatus
	Title  string
	Limit  kanban.WIPLimit
	Cards  []kanban.Card
}

// BoardView is the full board: columns (in board order) with their cards,
// plus the active sprint (nil when no sprint is active).
type BoardView struct {
	Workspace    string
	Columns      []ColumnView
	ActiveSprint *kanban.Sprint
}


// WIPColumn reports a column's WIP limit versus its current occupancy.
type WIPColumn struct {
	Status   kanban.CardStatus
	Limit    kanban.WIPLimit
	Count    int
	Exceeded bool
}

// Stats summarises card counts across the board.
type Stats struct {
	ByStatus map[kanban.CardStatus]int
	Total    int
	Done     int
}

// BoardService provides read-only board aggregation. It performs no status
// transitions (that is CardService's responsibility).
type BoardService struct {
	cards      kanban.CardReader
	querier    kanban.CardQuerier
	board      kanban.BoardRepo
	sprints    kanban.SprintRepo
	workspace  string
	authorizer workspace.Authorizer
}

// NewBoardService wires a BoardService.
func NewBoardService(cards kanban.CardReader, querier kanban.CardQuerier, board kanban.BoardRepo, sprints kanban.SprintRepo, workspace string) *BoardService {
	return &BoardService{cards: cards, querier: querier, board: board, sprints: sprints, workspace: workspace}
}


// WithAuthorizer attaches a workspace authorizer for cross-workspace View/WIP
// validation. Returns the same instance for chaining.
func (s *BoardService) WithAuthorizer(auth workspace.Authorizer) *BoardService {
	s.authorizer = auth
	return s
}

// View returns the board grouped by column. Terminal cards are included only
// when includeDone is true. workspaceID overrides the service-level workspace
// when non-empty; cross-workspace overrides are validated by the authorizer.
func (s *BoardService) View(ctx context.Context, includeDone bool, workspaceID string) (BoardView, error) {
	ws := workspaceID
	if ws == "" {
		ws = s.workspace
	}
	if ws != s.workspace && s.authorizer != nil {
		ok, err := s.authorizer.IsAuthorized(ctx, s.workspace, ws)
		if err != nil {
			return BoardView{}, err
		}
		if !ok {
			return BoardView{}, workspace.ErrUnauthorized
		}
	}
	board, err := s.board.GetBoard(ctx, ws)
	if err != nil {
		return BoardView{}, err
	}
	all, err := s.cards.ListCards(ctx, kanban.CardFilter{IncludeDone: includeDone, WorkspaceID: ws})
	if err != nil {
		return BoardView{}, err
	}
	byStatus := map[kanban.CardStatus][]kanban.Card{}
	for _, c := range all {
		byStatus[c.Status] = append(byStatus[c.Status], c)
	}
	view := BoardView{Workspace: board.Workspace, Columns: make([]ColumnView, 0, len(board.Columns))}
	for _, col := range board.Columns {
		view.Columns = append(view.Columns, ColumnView{
			Status: col.Status,
			Title:  col.Title,
			Limit:  col.Limit,
			Cards:  byStatus[col.Status],
		})
	}
	// Populate the active sprint with its Goal when a SprintRepo is wired.
	if s.sprints != nil {
		if sprints, err := s.sprints.ListSprints(ctx); err == nil {
			for i := range sprints {
				if sprints[i].Status == kanban.SprintActive {
					sp := sprints[i]
					view.ActiveSprint = &sp
					break
				}
			}
		}
	}
	return view, nil
}


// WIP reports limit-versus-occupancy for every board column with a configured
// limit. Unlimited columns are omitted. workspaceID overrides the service-level
// workspace when non-empty; cross-workspace overrides are validated by the authorizer.
func (s *BoardService) WIP(ctx context.Context, workspaceID string) ([]WIPColumn, error) {
	ws := workspaceID
	if ws == "" {
		ws = s.workspace
	}
	if ws != s.workspace && s.authorizer != nil {
		ok, err := s.authorizer.IsAuthorized(ctx, s.workspace, ws)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, workspace.ErrUnauthorized
		}
	}
	board, err := s.board.GetBoard(ctx, ws)
	if err != nil {
		return nil, err
	}
	out := make([]WIPColumn, 0)
	for _, col := range board.Columns {
		if col.Limit.Unlimited() {
			continue
		}
		count, err := s.board.CountInColumn(ctx, col.Status)
		if err != nil {
			return nil, err
		}
		out = append(out, WIPColumn{
			Status:   col.Status,
			Limit:    col.Limit,
			Count:    count,
			Exceeded: col.Limit.Exceeds(count),
		})
	}
	return out, nil
}

// Statistics returns card counts per status plus totals. The done count feeds
// simple throughput reporting.
func (s *BoardService) Statistics(ctx context.Context) (Stats, error) {
	statuses := []kanban.CardStatus{
		kanban.StatusBacklog, kanban.StatusGrooming, kanban.StatusReady,
		kanban.StatusDoing, kanban.StatusReview, kanban.StatusBlocked,
		kanban.StatusTested, kanban.StatusDone, kanban.StatusDiscarded,
	}
	st := Stats{ByStatus: map[kanban.CardStatus]int{}}
	for _, status := range statuses {
		n, err := s.querier.CountByStatus(ctx, status)
		if err != nil {
			return Stats{}, err
		}
		st.ByStatus[status] = n
		st.Total += n
		if status == kanban.StatusDone {
			st.Done = n
		}
	}
	return st, nil
}
