package raghttp

import (
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	"crypto/sha256"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
)

// infraTopologyIndex is a process-lifetime registry for topology delta indexing.
var infraTopologyIndex = &FileIndexRegistry{hashes: make(map[string][32]byte)}

// infraDirs are the subdirectory prefixes considered infra-relevant.
var infraDirs = []string{"terraform", "manifests", "deploy", "iam", "pubsub"}

// RAGTopologyHandlers dispatches POST /tools/rag.infra-topology-index.
type RAGTopologyHandlers struct{ svc RAGService }

// NewRAGTopologyHandlers constructs the handler.
func NewRAGTopologyHandlers(svc RAGService) *RAGTopologyHandlers {
	return &RAGTopologyHandlers{svc: svc}
}

// Register attaches the endpoint to mux.
func (h *RAGTopologyHandlers) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools/rag.infra-topology-index", h.handleTopologyIndex)
}

// ── DTOs ─────────────────────────────────────────────────────────────────────

type ragTopologyIndexReq struct {
	WorkspaceRoot string `json:"workspace_root"`
}

// ── Handler ──────────────────────────────────────────────────────────────────

func (h *RAGTopologyHandlers) handleTopologyIndex(w http.ResponseWriter, r *http.Request) {
	var req ragTopologyIndexReq
	if !httputil.DecodeJSON(w, r, &req) {
		return
	}
	if req.WorkspaceRoot == "" {
		httputil.WriteError(w, http.StatusBadRequest, "workspace_root is required")
		return
	}

	docs, skipped, errCount := walkInfraTopology(req.WorkspaceRoot, infraTopologyIndex)
	if len(docs) > 0 {
		if err := h.svc.Index(r.Context(), docs...); err != nil {
			httputil.WriteError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	httputil.WriteJSON(w, http.StatusOK, ragIndexResp{Indexed: len(docs), Skipped: skipped, Errors: errCount})
}

// walkInfraTopology discovers .tf/.yaml/.yml/.json files under infra-relevant
// subdirectories of root and returns them as Documents tagged with
// namespace=infra-topology and kind=<inferred>. Hidden directories are always
// skipped; additional exclusions are read from <root>/.domain-and-rag-ignore
// (fallback: ragDefaultIgnore).
func walkInfraTopology(root string, reg *FileIndexRegistry) (docs []domrag.Document, skipped, errCount int) {
	ignorePatterns := readIgnorePatterns(root)

	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			errCount++
			return nil
		}

		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)

		if d.IsDir() {
			if strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			if ragMatchesIgnore(rel, ignorePatterns) {
				return filepath.SkipDir
			}
			return nil
		}

		if ragMatchesIgnore(rel, ignorePatterns) {
			return nil
		}

		if !underInfraDir(rel) {
			return nil
		}

		ext := strings.ToLower(filepath.Ext(path))
		if ext != ".tf" && ext != ".yaml" && ext != ".yml" && ext != ".json" {
			return nil
		}

		data, err := os.ReadFile(path)
		if err != nil {
			errCount++
			return nil
		}
		hash := sha256.Sum256(data)
		if reg.unchanged(path, hash) {
			skipped++
			return nil
		}
		reg.record(path, hash)

		docs = append(docs, domrag.Document{
			ID:     fmt.Sprintf("infra-topo:%s", rel),
			Source: rel,
			Text:   string(data),
			Metadata: map[string]string{
				"source":    rel,
				"ext":       ext,
				"namespace": "infra-topology",
				"kind":      inferKind(rel, ext),
			},
		})
		return nil
	})
	return
}


// underInfraDir reports whether rel is under any of the infra directory prefixes.
func underInfraDir(rel string) bool {
	parts := strings.Split(filepath.ToSlash(rel), "/")
	if len(parts) == 0 {
		return false
	}
	top := strings.ToLower(parts[0])
	for _, d := range infraDirs {
		if top == d {
			return true
		}
	}
	return false
}

// inferKind maps a file path + extension to a topology kind label.
func inferKind(rel, ext string) string {
	lower := strings.ToLower(rel)
	switch {
	case ext == ".tf":
		return "terraform"
	case strings.Contains(lower, "iam"):
		return "iam"
	case strings.Contains(lower, "pubsub"):
		return "pubsub"
	default:
		return "manifest"
	}
}
