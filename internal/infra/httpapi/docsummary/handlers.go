// Package docsummaryhttp is the HTTP adapter of doc_summarize: POST /tools/doc.summarize.
// It depends on the application Summarizer and on the domain errors only.
package docsummaryhttp

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	app "github.com/samuraisatoshi/ukar/internal/app/docsummary"
	ds "github.com/samuraisatoshi/ukar/internal/domain/docsummary"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// maxBodyBytes is the largest request body: 64 KiB.
const maxBodyBytes = 64 << 10

// Handlers serves the doc_summarize endpoint on a Summarizer.
type Handlers struct {
	svc app.Summarizer
}

// NewHandlers builds the handlers. A nil Summarizer wraps ds.ErrInvalid.
func NewHandlers(svc app.Summarizer) (*Handlers, error) {
	if svc == nil {
		return nil, fmt.Errorf("docsummary http: the summarizer is nil: %w", ds.ErrInvalid)
	}
	return &Handlers{svc: svc}, nil
}

// Register attaches POST /tools/doc.summarize to mux.
func (h *Handlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/doc.summarize", h.handleSummarize)
}

type summarizeReq struct {
	Target    string `json:"target"`
	Type      string `json:"type"`
	Need      string `json:"need"`
	Lang      string `json:"lang"`
	ModelRole string `json:"model_role"`
}

func (h *Handlers) handleSummarize(w http.ResponseWriter, r *http.Request) {
	req, err := decodeRequest(w, r)
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	ctx := r.Context()
	if id := r.Header.Get(workspaceHeader); id != "" {
		ctx = WithWorkspaceID(ctx, id)
	}
	sum, err := h.svc.Summarize(ctx, req)
	if err != nil {
		httputil.WriteError(w, statusOf(err), err.Error())
		return
	}
	body, err := json.Marshal(sum)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, fmt.Sprintf("docsummary http: write the summary: %v", err))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body) // the status is sent: a failed write has no other channel
}

// decodeRequest reads one JSON object of at most maxBodyBytes. Every failure is a 400 for the caller.
func decodeRequest(w http.ResponseWriter, r *http.Request) (app.Request, error) {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	dec.DisallowUnknownFields()
	var in summarizeReq
	if err := dec.Decode(&in); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			return app.Request{}, fmt.Errorf("request body is larger than %d bytes", maxBodyBytes)
		}
		return app.Request{}, fmt.Errorf("invalid JSON body: %w", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return app.Request{}, errors.New("invalid JSON body: data after the request object")
	}
	return app.Request{Target: in.Target, Type: ds.SummaryType(in.Type), Need: in.Need, Lang: in.Lang, ModelRole: in.ModelRole}, nil
}

// statusOf maps an error of the service to an HTTP status. The order of the cases decides a mixed error.
func statusOf(err error) int {
	switch {
	case errors.Is(err, ds.ErrSensitiveSource), errors.Is(err, ds.ErrEgressDenied), errors.Is(err, ds.ErrOutsideWorkspace):
		return http.StatusForbidden
	case errors.Is(err, ds.ErrSourceNotFound):
		return http.StatusNotFound
	case errors.Is(err, ds.ErrInvalid), errors.Is(err, app.ErrUnsupportedType):
		return http.StatusBadRequest
	case errors.Is(err, ds.ErrModelFailed):
		return http.StatusBadGateway
	}
	return http.StatusInternalServerError
}
