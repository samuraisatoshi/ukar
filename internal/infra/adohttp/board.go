package adohttp

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/url"

	"github.com/samuraisatoshi/ukar/internal/domain/adoops"
	"github.com/samuraisatoshi/ukar/internal/domain/adopr"
)

// ── Board ─────────────────────────────────────────────────────────────────────

// ListBoardColumns returns the columns for a board in the given project/team.
func (c *Client) ListBoardColumns(ctx context.Context, projectID, teamID, boardID string) ([]adoops.BoardColumn, error) {
	u := boardURL(c.org, projectID, teamID, boardID, "columns")
	resp, err := c.get(ctx, u)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if err := c.checkStatus(resp); err != nil {
		return nil, err
	}
	return decodeBoardColumns(resp.Body)
}

// SetBoardColumns replaces the column definitions for a board.
func (c *Client) SetBoardColumns(ctx context.Context, projectID, teamID, boardID string, cols []adoops.BoardColumn) ([]adoops.BoardColumn, error) {
	u := boardURL(c.org, projectID, teamID, boardID, "columns")
	body := buildBoardColumnsBody(cols)
	resp, err := c.put(ctx, u, body)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if err := c.checkStatus(resp); err != nil {
		return nil, err
	}
	return decodeBoardColumns(resp.Body)
}

// GetBoardFieldMappings returns the card-colour / swimlane field mapping rules.
func (c *Client) GetBoardFieldMappings(ctx context.Context, projectID, teamID, boardID string) ([]adoops.BoardFieldMap, error) {
	u := boardURL(c.org, projectID, teamID, boardID, "cardsettings")
	resp, err := c.get(ctx, u)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if err := c.checkStatus(resp); err != nil {
		return nil, err
	}
	return decodeBoardFieldMappings(resp.Body)
}

// ── helpers ───────────────────────────────────────────────────────────────────

func boardURL(org, projectID, teamID, boardID, resource string) string {
	return fmt.Sprintf("%s/%s/%s/%s/_apis/work/boards/%s/%s?api-version=%s",
		adoBaseURL,
		url.PathEscape(org),
		url.PathEscape(projectID),
		url.PathEscape(teamID),
		url.PathEscape(boardID),
		resource,
		adoAPIVersion,
	)
}

func buildBoardColumnsBody(cols []adoops.BoardColumn) []map[string]any {
	out := make([]map[string]any, len(cols))
	for i, c := range cols {
		out[i] = map[string]any{
			"name":          c.Name,
			"columnType":    c.ColumnType,
			"isSplit":       c.IsSplit,
			"itemLimit":     c.ItemLimit,
			"stateMappings": c.StateMappings,
		}
	}
	return out
}

// ── decoders ──────────────────────────────────────────────────────────────────

type adoBoardColumn struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// ADO returns columnType as a string in newer API versions
	ColumnType    string            `json:"columnType"`
	IsSplit       bool              `json:"isSplit"`
	ItemLimit     int               `json:"itemLimit"`
	StateMappings map[string]string `json:"stateMappings"`
}

type adoBoardColumnsResp struct {
	Value []adoBoardColumn `json:"value"`
}

func decodeBoardColumns(r io.Reader) ([]adoops.BoardColumn, error) {
	var resp adoBoardColumnsResp
	if err := json.NewDecoder(r).Decode(&resp); err != nil {
		return nil, fmt.Errorf("%w: decode board columns: %v", adopr.ErrADORequest, err)
	}
	out := make([]adoops.BoardColumn, len(resp.Value))
	for i, c := range resp.Value {
		out[i] = adoops.BoardColumn{
			ID:            c.ID,
			Name:          c.Name,
			ColumnType:    c.ColumnType,
			IsSplit:       c.IsSplit,
			ItemLimit:     c.ItemLimit,
			StateMappings: c.StateMappings,
		}
	}
	return out, nil
}

type adoCardSettingsResp struct {
	Fields map[string]adoCardField `json:"fields"`
}

type adoCardField struct {
	Values map[string]string `json:"values"`
}

func decodeBoardFieldMappings(r io.Reader) ([]adoops.BoardFieldMap, error) {
	var resp adoCardSettingsResp
	if err := json.NewDecoder(r).Decode(&resp); err != nil {
		return nil, fmt.Errorf("%w: decode board field mappings: %v", adopr.ErrADORequest, err)
	}
	out := make([]adoops.BoardFieldMap, 0, len(resp.Fields))
	for field, f := range resp.Fields {
		out = append(out, adoops.BoardFieldMap{Field: field, Values: f.Values})
	}
	return out, nil
}
