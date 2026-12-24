package raghttp

// domainmap_analyzeall.go — POST /tools/domainmap.analyze-all
// (EP-DOMAINMAP-MULTI-ROOT card 5): iterates every registered DomainRoot ×
// requested modes and analyzes each, aggregating a per-target report. A
// failure analyzing one target does not abort the others — this is the
// entire point of the card (resolves the user's original complaint: "not
// possible to generate all map types in one pass").

import (
	"net/http"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

type analyzeAllReq struct {
	WorkspaceID string   `json:"workspace_id"`
	Modes       []string `json:"modes,omitempty"`
}

type analyzeAllItemResp struct {
	Name          string `json:"name"`
	Path          string `json:"path"`
	Language      string `json:"language,omitempty"`
	Mode          string `json:"mode"`
	EntityCount   int    `json:"entity_count,omitempty"`
	RelationCount int    `json:"relation_count,omitempty"`
	Status        string `json:"status"` // "ok" | "error"
	Error         string `json:"error,omitempty"`
}

type analyzeAllResp struct {
	Results []analyzeAllItemResp `json:"results"`
	Notice  string               `json:"notice,omitempty"`
}

func (h *DomainMapHandlers) handleAnalyzeAll(w http.ResponseWriter, r *http.Request) {
	var req analyzeAllReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}

	resolved, status, errMsg := resolveAnalyzeAllTargets(r.Context(), h.rootSvc, h.wsRepo, h.analyzeBase, req.WorkspaceID, req.Modes)
	if status != 0 {
		httputil.WriteError(w, status, errMsg)
		return
	}

	results := make([]analyzeAllItemResp, 0, len(resolved))
	for _, tg := range resolved {
		item := analyzeAllItemResp{Name: tg.Name, Path: tg.Root, Language: tg.Language, Mode: string(tg.Mode)}

		if tg.ResolveError != "" {
			item.Status = "error"
			item.Error = tg.ResolveError
			results = append(results, item)
			continue
		}

		snap, aerr := h.analyzer.Analyze(r, domainmap.ExtractOptions{
			Root:           tg.Root,
			Mode:           tg.Mode,
			WorkspaceID:    req.WorkspaceID,
			Language:       tg.Language,
			IgnorePatterns: tg.IgnorePatterns,
		})
		if aerr != nil {
			item.Status = "error"
			item.Error = aerr.Error()
			results = append(results, item)
			continue
		}

		item.Status = "ok"
		item.EntityCount = snap.EntityCount
		item.RelationCount = snap.RelationCount
		results = append(results, item)
	}

	httputil.WriteJSON(w, http.StatusOK, analyzeAllResp{Results: results, Notice: callNoticeFor(r.Context(), h.rootSvc, req.WorkspaceID)})
}
