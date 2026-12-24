package raghttp

import (
	"net/http"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/prompts"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// PromptHandlers exposes prompt registry inspection tools.
// POST /tools/prompt.list  — list all registered prompt keys
// POST /tools/prompt.get   — return system+user for a given key
type PromptHandlers struct{}

// NewPromptHandlers returns ready-to-use PromptHandlers.
func NewPromptHandlers() *PromptHandlers { return &PromptHandlers{} }

// Register attaches the endpoints to mux.
func (h *PromptHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/prompt.list", h.handleList)
	mux.HandleFunc("POST /tools/prompt.get", h.handleGet)
}

// ── prompt.list ───────────────────────────────────────────────────────────────

type promptEntry struct {
	Key         string   `json:"key"`
	Description string   `json:"description,omitempty"`
	Vars        []string `json:"vars,omitempty"`
}

func (h *PromptHandlers) handleList(w http.ResponseWriter, _ *http.Request) {
	keys := prompts.DefaultRegistry.Keys()
	entries := make([]promptEntry, 0, len(keys))
	for _, k := range keys {
		def, err := prompts.DefaultRegistry.Get(k)
		if err != nil {
			continue
		}
		entries = append(entries, promptEntry{
			Key:         k,
			Description: def.Description,
			Vars:        def.Vars,
		})
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"count":   len(entries),
		"prompts": entries,
	})
}

// ── prompt.get ────────────────────────────────────────────────────────────────

type promptGetReq struct {
	Key string `json:"key"`
}

type promptGetResp struct {
	Key         string   `json:"key"`
	Description string   `json:"description,omitempty"`
	Vars        []string `json:"vars,omitempty"`
	System      string   `json:"system"`
	User        string   `json:"user"`
}

func (h *PromptHandlers) handleGet(w http.ResponseWriter, r *http.Request) {
	var req promptGetReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.Key) == "" {
		httputil.WriteError(w, http.StatusBadRequest, "key is required")
		return
	}
	def, err := prompts.DefaultRegistry.Get(req.Key)
	if err != nil {
		httputil.WriteError(w, http.StatusNotFound, err.Error())
		return
	}
	httputil.WriteJSON(w, http.StatusOK, promptGetResp{
		Key:         def.Key,
		Description: def.Description,
		Vars:        def.Vars,
		System:      def.System,
		User:        def.User,
	})
}
