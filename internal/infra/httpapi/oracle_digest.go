package httpapi

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/app/oracledigest"
)

// OracleDigestHandlers dispatches oracle.digest-generate (CD-ORACLE-DIGEST-
// GENERATOR) and oracle.digest-backfill (CD-ORACLE-DIGEST-BACKFILL):
// oracle.digest-generate is a thin dry-run adapter reading one section of a
// real Oracle guide from disk and handing its body to oracledigest.
// DigestService; oracle.digest-backfill runs oracledigest.BackfillService
// sequentially over a list of guides, writing each one's companion
// "<slug>-digest.md" file, same per-item error aggregation as
// oracle.guide-factory-batch (one failure never aborts the rest).
type OracleDigestHandlers struct {
	svc       *oracledigest.DigestService
	backfill  *oracledigest.BackfillService
	guidesDir string
}

// NewOracleDigestHandlers constructs OracleDigestHandlers backed by svc and
// backfill, reading/writing guides under guidesDir (docs/oracle-guides/ in
// practice).
func NewOracleDigestHandlers(svc *oracledigest.DigestService, backfill *oracledigest.BackfillService, guidesDir string) *OracleDigestHandlers {
	return &OracleDigestHandlers{svc: svc, backfill: backfill, guidesDir: guidesDir}
}

// Register attaches oracle.digest-generate and oracle.digest-backfill to mux.
func (h *OracleDigestHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/oracle.digest-generate", h.handleGenerate)
	mux.HandleFunc("POST /tools/oracle.digest-backfill", h.handleBackfill)
}

type oracleDigestGenerateReq struct {
	GuideSlug   string `json:"guide_slug"`
	SectionSlug string `json:"section_slug"`
}

func (h *OracleDigestHandlers) handleGenerate(w http.ResponseWriter, r *http.Request) {
	var req oracleDigestGenerateReq
	if !decodeJSON(w, r, &req) {
		return
	}
	guideSlug := strings.TrimSpace(req.GuideSlug)
	sectionSlug := strings.TrimSpace(req.SectionSlug)
	if guideSlug == "" || sectionSlug == "" {
		writeError(w, http.StatusBadRequest, "guide_slug and section_slug are required")
		return
	}

	data, err := os.ReadFile(filepath.Join(h.guidesDir, guideSlug+".md"))
	if err != nil {
		writeError(w, http.StatusNotFound, "oracle.digest-generate: guide not found: "+guideSlug)
		return
	}
	body, ok := extractGuideSection(string(data), sectionSlug)
	if !ok {
		writeError(w, http.StatusNotFound, "oracle.digest-generate: guide "+guideSlug+" has no section "+sectionSlug)
		return
	}

	digest, err := h.svc.Generate(r.Context(), body)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "oracle.digest-generate: "+err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"digest":       digest,
		"guide_slug":   guideSlug,
		"section_slug": sectionSlug,
	})
}

type oracleDigestBackfillReq struct {
	GuideSlugs []string `json:"guide_slugs"`
}

type oracleDigestBackfillItemErr struct {
	GuideSlug string `json:"guide_slug"`
	Error     string `json:"error"`
}

type oracleDigestBackfillResult struct {
	GuideSlug         string `json:"guide_slug"`
	DigestGuidePath   string `json:"digest_guide_path"`
	SectionsProcessed int    `json:"sections_processed"`
}

func (h *OracleDigestHandlers) handleBackfill(w http.ResponseWriter, r *http.Request) {
	var req oracleDigestBackfillReq
	if !decodeJSON(w, r, &req) {
		return
	}
	if len(req.GuideSlugs) == 0 {
		writeError(w, http.StatusBadRequest, "guide_slugs must not be empty")
		return
	}

	var results []oracleDigestBackfillResult
	var errs []oracleDigestBackfillItemErr
	for _, slug := range req.GuideSlugs {
		slug = strings.TrimSpace(slug)
		result, err := h.backfill.BackfillGuide(r.Context(), slug)
		if err != nil {
			errs = append(errs, oracleDigestBackfillItemErr{GuideSlug: slug, Error: err.Error()})
			continue
		}
		results = append(results, oracleDigestBackfillResult{
			GuideSlug:         result.GuideSlug,
			DigestGuidePath:   result.DigestGuidePath,
			SectionsProcessed: result.SectionsProcessed,
		})
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"processed": len(results),
		"results":   results,
		"errors":    errs,
	})
}

// extractGuideSection returns the raw markdown body under "## slug" in doc,
// stopping at the next H2 heading. Deliberately independent from
// chunker.OracleChunker and from oracleguide.Reader's identical-looking
// helper -- three different layers (RAG indexing, webui rendering, digest
// generation) each with their own narrow need, none worth coupling together
// for ~15 lines (same call made in CD-ORACLE-GUIDE-RENDERER's grooming).
func extractGuideSection(doc, slug string) (body string, ok bool) {
	marker := "## " + slug
	lines := strings.Split(doc, "\n")
	start := -1
	for i, ln := range lines {
		if ln == marker {
			start = i + 1
			break
		}
	}
	if start == -1 {
		return "", false
	}
	end := len(lines)
	for i := start; i < len(lines); i++ {
		if strings.HasPrefix(lines[i], "## ") {
			end = i
			break
		}
	}
	return strings.TrimSpace(strings.Join(lines[start:end], "\n")), true
}
