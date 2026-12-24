package datahttp

import (
	"encoding/csv"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// DataCsvHandlers dispatches POST /tools/data.csv-query.
type DataCsvHandlers struct {
	provider WorkspacePathProvider // nil = fall back to UKAR_WORKSPACE_ROOT env var
}

// NewDataCsvHandlers constructs DataCsvHandlers without a provider (legacy: uses UKAR_WORKSPACE_ROOT).
func NewDataCsvHandlers() *DataCsvHandlers { return &DataCsvHandlers{} }

// NewDataCsvHandlersWithProvider constructs DataCsvHandlers backed by a WorkspacePathProvider.
// When workspace_id is present in the request, the provider resolves the path; otherwise falls
// back to UKAR_WORKSPACE_ROOT.
func NewDataCsvHandlersWithProvider(p WorkspacePathProvider) *DataCsvHandlers {
	return &DataCsvHandlers{provider: p}
}

// Register attaches the data.csv-query endpoint to mux.
func (h *DataCsvHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/data.csv-query", h.handleQuery)
}

// ── DTOs ──────────────────────────────────────────────────────────────────────

type csvFilter struct {
	Column string `json:"column"`
	Op     string `json:"op"` // eq, ne, gt, lt, contains
	Value  string `json:"value"`
}

type dataCsvQueryReq struct {
	WorkspaceID *string    `json:"workspace_id,omitempty"`
	FilePath    string     `json:"file_path"`
	Filter      *csvFilter `json:"filter,omitempty"`
	Columns     []string   `json:"columns,omitempty"`
	Limit       int        `json:"limit,omitempty"`
}

type dataCsvQueryResp struct {
	Rows  []map[string]string `json:"rows"`
	Count int                 `json:"count"`
}

const csvDefaultLimit = 100
const csvMaxLimit = 1000

// ── Handler ───────────────────────────────────────────────────────────────────

func (h *DataCsvHandlers) handleQuery(w http.ResponseWriter, r *http.Request) {
	var req dataCsvQueryReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.FilePath) == "" {
		httputil.WriteError(w, http.StatusBadRequest, "file_path is required")
		return
	}

	// Path traversal guard — OWASP A01 (fail-closed).
	// When workspace_id is supplied and a provider is wired, delegate to the provider
	// so the path is resolved relative to workspace.Directory. Otherwise fall back to
	// UKAR_WORKSPACE_ROOT (legacy / no-provider callers).
	var safePath string
	if h.provider != nil && req.WorkspaceID != nil && strings.TrimSpace(*req.WorkspaceID) != "" {
		var provErr error
		safePath, provErr = h.provider.Resolve(r.Context(), *req.WorkspaceID, req.FilePath)
		if provErr != nil {
			httputil.WriteError(w, http.StatusBadRequest, "file_path must be within workspace root")
			return
		}
	} else {
		workspaceRoot := os.Getenv("UKAR_WORKSPACE_ROOT")
		var guardErr error
		safePath, guardErr = confineCSVPath(workspaceRoot, req.FilePath)
		if guardErr != nil {
			httputil.WriteError(w, http.StatusBadRequest, "file_path must be within workspace root")
			return
		}
	}

	limit := req.Limit
	if limit <= 0 {
		limit = csvDefaultLimit
	}
	if limit > csvMaxLimit {
		limit = csvMaxLimit
	}

	rows, err := readCSV(safePath, req.Filter, req.Columns, limit)
	if err != nil {
		if os.IsNotExist(err) {
			httputil.WriteError(w, http.StatusNotFound, "file not found")
			return
		}
		var csvErr *csv.ParseError
		if errors.As(err, &csvErr) {
			httputil.WriteError(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}

	httputil.WriteJSON(w, http.StatusOK, dataCsvQueryResp{Rows: rows, Count: len(rows)})
}

// confineCSVPath validates that cleaned(filePath) is contained within root.
// Returns the safe absolute path on success, or an error when:
//   - root is empty (fail-closed)
//   - filePath resolves outside root (traversal attempt, sibling escape, absolute path)
func confineCSVPath(root, filePath string) (string, error) {
	if root == "" {
		return "", errors.New("UKAR_WORKSPACE_ROOT not configured")
	}
	cleanedRoot := filepath.Clean(root)
	// Compute absolute path of the requested file.
	abs, err := filepath.Abs(filepath.Clean(filePath))
	if err != nil {
		return "", err
	}
	// Require abs == cleanedRoot OR abs starts with cleanedRoot + separator.
	// Using separator prevents sibling-escape: /srv/ws vs /srv/ws-secret.
	rootWithSep := cleanedRoot + string(filepath.Separator)
	if abs != cleanedRoot && !strings.HasPrefix(abs, rootWithSep) {
		return "", errors.New("path outside workspace root")
	}
	return abs, nil
}

// readCSV reads and filters a CSV file, projecting only the requested columns.
func readCSV(path string, filter *csvFilter, columns []string, limit int) ([]map[string]string, error) {
	f, err := os.Open(path) // #nosec G304 — path validated by confineCSVPath (workspace root guard)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	reader := csv.NewReader(f)
	headers, err := reader.Read()
	if err != nil {
		return nil, err
	}

	colIndex := make(map[string]int, len(headers))
	for i, h := range headers {
		colIndex[h] = i
	}

	projectCols := columns
	if len(projectCols) == 0 {
		projectCols = headers
	}

	var results []map[string]string
	for len(results) < limit {
		record, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if filter != nil && !applyFilter(record, colIndex, filter) {
			continue
		}
		row := make(map[string]string, len(projectCols))
		for _, col := range projectCols {
			if idx, ok := colIndex[col]; ok && idx < len(record) {
				row[col] = record[idx]
			}
		}
		results = append(results, row)
	}
	if results == nil {
		results = []map[string]string{}
	}
	return results, nil
}

// applyFilter returns true if the record passes the filter predicate.
func applyFilter(record []string, colIndex map[string]int, f *csvFilter) bool {
	idx, ok := colIndex[f.Column]
	if !ok || idx >= len(record) {
		return false
	}
	cell := record[idx]
	switch f.Op {
	case "eq":
		return cell == f.Value
	case "ne":
		return cell != f.Value
	case "gt":
		return cell > f.Value
	case "lt":
		return cell < f.Value
	case "contains":
		return strings.Contains(cell, f.Value)
	default:
		return false
	}
}
