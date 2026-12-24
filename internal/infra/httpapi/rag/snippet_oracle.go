package raghttp

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/app/ref"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi/wire"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// RefReader reads one page of a reference (satisfied by *ref.Registry).
type RefReader interface {
	Resolve(ctx context.Context, scope ref.Scope, reference string, offset, limit int) (ref.Chunk, error)
}

// WithRefs wires the ref registry used to read oracle refs.
func (h *RAGSnippetHandlers) WithRefs(r RefReader) *RAGSnippetHandlers {
	h.refs = r
	return h
}

// oracleRefID accepts ref:oracle:<id> and the short oracle:<id> form.
func oracleRefID(reference string) (string, bool) {
	if id, ok := strings.CutPrefix(reference, "ref:oracle:"); ok {
		return id, true
	}
	return strings.CutPrefix(reference, "oracle:")
}

// refStatus maps ref errors to HTTP statuses; any other error is a 500.
func refStatus(err error) int {
	switch {
	case errors.Is(err, ref.ErrBadRef):
		return http.StatusBadRequest
	case errors.Is(err, ref.ErrUnknownRef), errors.Is(err, ref.ErrExpired):
		return http.StatusNotFound
	case errors.Is(err, ref.ErrForbidden):
		return http.StatusForbidden
	case errors.Is(err, ref.ErrUnavailable):
		return http.StatusServiceUnavailable
	}
	return http.StatusInternalServerError
}

// oracleSnippet reads one oracle chunk from start_line (default 1) through the registry.
func (h *RAGSnippetHandlers) oracleSnippet(w http.ResponseWriter, r *http.Request, id string, req ragSnippetReq, f wire.Format) {
	if h.refs == nil {
		httputil.WriteError(w, http.StatusUnprocessableEntity, "oracle refs need the ref registry, which rag.snippet does not have here: use ref_read")
		return
	}
	offset := req.StartLine - 1
	if offset < 0 {
		offset = 0
	}
	limit := ref.MaxLimit
	if req.EndLine >= req.StartLine && req.StartLine > 0 {
		limit = req.EndLine - req.StartLine + 1
	}
	scope := ref.Scope{WorkspaceID: r.Header.Get("X-Ukar-Workspace"), WorkspaceOnly: true}
	canonical := ref.Format("oracle", id)
	c, err := h.refs.Resolve(r.Context(), scope, canonical, offset, limit)
	if err != nil {
		httputil.WriteError(w, refStatus(err), err.Error())
		return
	}
	lines := strings.Split(strings.TrimSuffix(c.Text, "\n"), "\n")
	if c.Text == "" {
		lines = nil
	}
	if f != wire.FormatFull {
		wire.Write(w, http.StatusOK, buildSnippetBrief(canonical, lines, offset+1, req.Opts), req.Fields)
		return
	}
	out := make([]ragSnippetLine, 0, len(lines))
	for i, l := range lines {
		out = append(out, ragSnippetLine{Line: offset + i + 1, Text: l})
	}
	httputil.WriteJSON(w, http.StatusOK, ragSnippetResp{Path: canonical, Lines: out})
}
