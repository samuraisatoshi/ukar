package azuredevops

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// ── DTOs ─────────────────────────────────────────────────────────────────────

// WorkItemComment is a single comment on an ADO work item.
type WorkItemComment struct {
	ID        int       `json:"id"`
	Text      string    `json:"text"`
	Author    string    `json:"author"`
	CreatedAt time.Time `json:"createdAt"`
}

// CommentsListResult is the return value of CommentsService.List.
type CommentsListResult struct {
	WorkItemID int               `json:"work_item_id"`
	TotalCount int               `json:"total_count"`
	Comments   []WorkItemComment `json:"comments"`
}

// BoardColumn represents an Azure DevOps board column.
type BoardColumn struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	ItemLimit       int    `json:"itemLimit"`
	ColumnType      string `json:"columnType"` // incoming | inProgress | outgoing
	IsSplit         bool   `json:"isSplit"`
	StateMappings   map[string]string `json:"stateMappings,omitempty"`
}

// CommentsService implements work item comment operations.
type CommentsService struct {
	c *ADOClient
}

// NewCommentsService constructs a CommentsService.
func NewCommentsService(c *ADOClient) *CommentsService { return &CommentsService{c: c} }

// List returns comments for a work item, optionally filtered by sinceID.
func (s *CommentsService) List(ctx context.Context, org, project string, workItemID, sinceID int) (*CommentsListResult, error) {
	path := fmt.Sprintf("wit/workItems/%d/comments", workItemID)
	params := map[string]string{"$expand": "all"}
	if sinceID > 0 {
		params["fromRevisionId"] = fmt.Sprintf("%d", sinceID)
	}

	raw, err := s.c.Get(ctx, project, path, params)
	if err != nil {
		return nil, err
	}

	var page struct {
		TotalCount int `json:"totalCount"`
		Comments   []struct {
			ID          int    `json:"id"`
			Text        string `json:"text"`
			CreatedBy   struct {
				DisplayName string `json:"displayName"`
			} `json:"createdBy"`
			CreatedDate time.Time `json:"createdDate"`
		} `json:"comments"`
	}
	if err := json.Unmarshal(raw, &page); err != nil {
		return nil, fmt.Errorf("ado.comments-list: decode: %w", err)
	}

	result := &CommentsListResult{
		WorkItemID: workItemID,
		TotalCount: page.TotalCount,
		Comments:   make([]WorkItemComment, len(page.Comments)),
	}
	for i, c := range page.Comments {
		result.Comments[i] = WorkItemComment{
			ID:        c.ID,
			Text:      stripHTML(c.Text),
			Author:    c.CreatedBy.DisplayName,
			CreatedAt: c.CreatedDate,
		}
	}
	return result, nil
}

// Reply posts a new comment on a work item.
func (s *CommentsService) Reply(ctx context.Context, org, project string, workItemID int, text string) error {
	path := fmt.Sprintf("wit/workItems/%d/comments", workItemID)
	body := map[string]string{"text": text}
	_, err := s.c.Post(ctx, project, path, body)
	return err
}

// ── BoardService ─────────────────────────────────────────────────────────────

// BoardService implements board configuration operations.
type BoardService struct {
	c *ADOClient
}

// NewBoardService constructs a BoardService.
func NewBoardService(c *ADOClient) *BoardService { return &BoardService{c: c} }

// GetColumns returns the columns of the default board for a team.
func (s *BoardService) GetColumns(ctx context.Context, project, team, board string) ([]BoardColumn, error) {
	if board == "" {
		board = "Stories"
	}
	path := fmt.Sprintf("%s/%s/_apis/work/boards/%s/columns", project, team, board)
	raw, err := s.c.Get(ctx, "", path, nil)
	if err != nil {
		return nil, err
	}

	var page struct {
		Value []BoardColumn `json:"value"`
	}
	if err := json.Unmarshal(raw, &page); err != nil {
		return nil, fmt.Errorf("ado.board-columns: decode: %w", err)
	}
	return page.Value, nil
}

// SetupUkarColumns configures the board with the UKAR kanban pipeline layout.
// Base layout (8 columns): Backlog → Grooming → Ready → Doing → Review → Blocked → Tested → Done.
// When includeFormalSpec is true, a "Formal Spec" column is inserted after Grooming.
// dryRun=true reports what would change without applying.
func (s *BoardService) SetupUkarColumns(ctx context.Context, project, team string, includeFormalSpec, dryRun bool) (string, error) {
	columns := buildUkarColumns(includeFormalSpec)

	colNames := func(cols []map[string]any) []string {
		out := make([]string, len(cols))
		for i, c := range cols {
			if n, ok := c["name"].(string); ok {
				out[i] = n
			}
		}
		return out
	}

	if dryRun {
		names := colNames(columns)
		return fmt.Sprintf("DRY RUN — would set %d columns: %s", len(columns), strings.Join(names, " → ")), nil
	}

	board := "Stories"
	path := fmt.Sprintf("%s/%s/_apis/work/boards/%s/columns", project, team, board)
	_, err := s.c.PatchJSON(ctx, "", path, columns)
	if err != nil {
		return "", err
	}

	names := colNames(columns)
	return fmt.Sprintf("Board configured: %d columns → %s", len(columns), strings.Join(names, " → ")), nil
}

// ── helpers ───────────────────────────────────────────────────────────────────

func buildUkarColumns(includeFormalSpec bool) []map[string]any {
	base := []string{"Backlog", "Grooming", "Ready", "Doing", "Review", "Blocked", "Tested", "Done"}
	if includeFormalSpec {
		after := make([]string, 0, len(base)+1)
		for _, name := range base {
			after = append(after, name)
			if name == "Grooming" {
				after = append(after, "Formal Spec")
			}
		}
		base = after
	}

	cols := make([]map[string]any, len(base))
	for i, name := range base {
		ct := "inProgress"
		if name == "Backlog" {
			ct = "incoming"
		} else if name == "Done" {
			ct = "outgoing"
		}
		cols[i] = map[string]any{"name": name, "columnType": ct, "itemLimit": 0, "isSplit": false}
	}
	return cols
}

// stripHTML removes basic HTML tags from ADO comment text.
func stripHTML(s string) string {
	var b strings.Builder
	inTag := false
	for _, r := range s {
		switch {
		case r == '<':
			inTag = true
		case r == '>':
			inTag = false
		case !inTag:
			b.WriteRune(r)
		}
	}
	return strings.TrimSpace(b.String())
}
