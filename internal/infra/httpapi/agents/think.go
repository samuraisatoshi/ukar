package agentshttp

import (
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	"net/http"

	appthink "github.com/samuraisatoshi/ukar/internal/app/reflexion"
	domain "github.com/samuraisatoshi/ukar/internal/domain/reflexion"
	infrathink "github.com/samuraisatoshi/ukar/internal/infra/reflexion"
	"github.com/samuraisatoshi/ukar/internal/infra/ollama"
)

// ThinkHandlers exposes POST /tools/reflexion.
type ThinkHandlers struct {
	uc *appthink.ThinkUseCases
}

// NewThinkHandlers constructs ThinkHandlers with the default Ollama
// producer/reviewer, backed by the shared ollama.Client (Cloud/local routing,
// usage-limit cooldown fallback — CD-REFLEXION-OLLAMA-RELIABILITY).
func NewThinkHandlers() *ThinkHandlers {
	client := ollama.NewClient()
	producer := infrathink.NewOllamaProducer(client)
	reviewer := infrathink.NewOllamaReviewer(client)
	return &ThinkHandlers{uc: appthink.NewThinkUseCases(producer, reviewer)}
}

// NewThinkHandlersWithUC injects a pre-built use case (for testing).
func NewThinkHandlersWithUC(uc *appthink.ThinkUseCases) *ThinkHandlers {
	return &ThinkHandlers{uc: uc}
}

func (h *ThinkHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/reflexion", h.handle)
}

// ── request / response ────────────────────────────────────────────────────────

type thinkRequest struct {
	Question  string            `json:"question"`
	Context   map[string]string `json:"context,omitempty"`
	Model     string            `json:"model,omitempty"`
	MaxCycles int               `json:"max_cycles,omitempty"`
}

type thinkResponse struct {
	Analysis        string   `json:"analysis"`
	Pros            []string `json:"pros"`
	Cons            []string `json:"cons"`
	Recommendation  string   `json:"recommendation"`
	ConfidenceScore float64  `json:"confidence_score"`
	CyclesRun       int      `json:"cycles_run"`
	FinalVerdict    string   `json:"final_verdict"`
}

func (h *ThinkHandlers) handle(w http.ResponseWriter, r *http.Request) {
	var req thinkRequest
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}

	if req.Question == "" {
		httputil.WriteError(w, http.StatusBadRequest, "question is required")
		return
	}
	if req.MaxCycles < 0 || req.MaxCycles > 5 {
		httputil.WriteError(w, http.StatusBadRequest, "max_cycles must be between 0 and 5")
		return
	}

	input := &domain.ThinkInput{
		Question:  req.Question,
		Context:   req.Context,
		Model:     req.Model,
		MaxCycles: req.MaxCycles,
	}

	session, err := h.uc.Execute(r.Context(), input)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}

	httputil.WriteJSON(w, http.StatusOK, thinkResponse{
		Analysis:        session.Analysis,
		Pros:            session.Pros,
		Cons:            session.Cons,
		Recommendation:  session.Recommendation,
		ConfidenceScore: session.ConfidenceScore,
		CyclesRun:       session.CyclesRun,
		FinalVerdict:    string(session.FinalVerdict),
	})
}
