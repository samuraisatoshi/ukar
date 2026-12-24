// Package oracle — reindex_service.go
// ReindexService rebuilds the oracle RAG namespace from disk: audits each guide,
// removes orphan chunks, and upserts valid documents. Implements CD-1066.
package oracle

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
)

// OracleReindexStore provides list/delete access to the oracle RAG index.
// *postgres.PgOracleStore satisfies this interface structurally.
type OracleReindexStore interface {
	ListOracleGuides(ctx context.Context) (map[string]time.Time, error)
	DeleteOracleBySourceGuide(ctx context.Context, sourceGuides ...string) (int, error)
}

// OracleDocIndexer can upsert documents into the oracle RAG namespace.
// *ragapp.Service satisfies this interface structurally.
type OracleDocIndexer interface {
	IndexOracle(ctx context.Context, docs ...domrag.Document) error
}

// ReindexResult is the structured output returned by oracle.reindex.
type ReindexResult struct {
	IndexedFiles      int             `json:"indexed_files"`
	ChunksCreated     int             `json:"chunks_created"` // guide docs sent to RAG indexer
	ChunksRemoved     int             `json:"chunks_removed"` // orphan chunks deleted
	ViolationsSkipped []ViolationSkip `json:"violations_skipped"`
}

// ViolationSkip records a guide that was skipped due to schema violations.
type ViolationSkip struct {
	File   string `json:"file"`
	Reason string `json:"reason"`
}

// ReindexService rebuilds the oracle RAG index from the guides directory.
type ReindexService struct {
	guidesDir string
	store     OracleReindexStore
	indexer   OracleDocIndexer
}

// NewReindexService constructs a ReindexService.
// guidesDir falls back to $UKAR_ORACLE_GUIDES_PATH or docs/oracle-guides/ (cwd).
func NewReindexService(guidesDir string, store OracleReindexStore, indexer OracleDocIndexer) *ReindexService {
	if guidesDir == "" {
		guidesDir = os.Getenv("UKAR_ORACLE_GUIDES_PATH")
	}
	if guidesDir == "" {
		if root := os.Getenv("REPO_ROOT"); root != "" {
			guidesDir = filepath.Join(root, "docs", "oracle-guides")
		}
	}
	if guidesDir == "" {
		wd, _ := os.Getwd()
		guidesDir = filepath.Join(wd, "docs", "oracle-guides")
	}
	return &ReindexService{guidesDir: guidesDir, store: store, indexer: indexer}
}

// Reindex performs a full oracle RAG rebuild: audits guides, removes orphans,
// upserts valid documents, and returns a summary report.
func (s *ReindexService) Reindex(ctx context.Context) (ReindexResult, error) {
	// 1. Read and audit disk guides.
	diskGuides, skipped, err := s.readValidGuides()
	if err != nil {
		return ReindexResult{}, fmt.Errorf("oracle.reindex: read guides: %w", err)
	}

	// 2. Detect orphans: indexed in RAG but no file on disk.
	indexed, err := s.store.ListOracleGuides(ctx)
	if err != nil {
		return ReindexResult{}, fmt.Errorf("oracle.reindex: list indexed: %w", err)
	}

	var orphans []string
	for sg := range indexed {
		if _, ok := diskGuides[sg]; !ok {
			orphans = append(orphans, sg)
		}
	}

	// 3. Remove orphan chunks.
	removed := 0
	if len(orphans) > 0 {
		removed, err = s.store.DeleteOracleBySourceGuide(ctx, orphans...)
		if err != nil {
			return ReindexResult{}, fmt.Errorf("oracle.reindex: delete orphans: %w", err)
		}
	}

	// 4. Upsert valid guides into oracle namespace.
	docs := make([]domrag.Document, 0, len(diskGuides))
	for sg, content := range diskGuides {
		docs = append(docs, domrag.Document{
			ID:     "oracle-guide-" + sg,
			Source: filepath.Join("docs", "oracle-guides", sg+".md"),
			Text:   content,
			Metadata: map[string]string{
				"source_guide": sg,
				"namespace":    "oracle",
			},
		})
	}
	if len(docs) > 0 {
		if err := s.indexer.IndexOracle(ctx, docs...); err != nil {
			return ReindexResult{}, fmt.Errorf("oracle.reindex: index docs: %w", err)
		}
	}

	if len(skipped) > 0 {
		files := make([]string, 0, len(skipped))
		for _, v := range skipped {
			files = append(files, v.File+" ("+v.Reason+")")
		}
		slog.Warn("oracle.reindex: guides skipped due to schema violations",
			"count", len(skipped), "guides", strings.Join(files, "; "))
	}

	return ReindexResult{
		IndexedFiles:      len(docs),
		ChunksCreated:     len(docs),
		ChunksRemoved:     removed,
		ViolationsSkipped: skipped,
	}, nil
}

// readValidGuides reads all .md files, audits each, and returns guides that
// pass audit (map[sourceGuide]content) plus a list of skipped files.
func (s *ReindexService) readValidGuides() (map[string]string, []ViolationSkip, error) {
	entries, err := os.ReadDir(s.guidesDir)
	if err != nil {
		if os.IsNotExist(err) {
			return map[string]string{}, nil, nil
		}
		return nil, nil, err
	}

	valid := make(map[string]string)
	var skipped []ViolationSkip

	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		data, readErr := os.ReadFile(filepath.Join(s.guidesDir, e.Name()))
		if readErr != nil {
			skipped = append(skipped, ViolationSkip{File: e.Name(), Reason: "read error: " + readErr.Error()})
			continue
		}

		violations := auditGuide(e.Name(), string(data))
		if len(violations) > 0 {
			types := make([]string, 0, len(violations))
			seen := map[ViolationType]bool{}
			for _, v := range violations {
				if !seen[v.ViolationType] {
					seen[v.ViolationType] = true
					types = append(types, string(v.ViolationType))
				}
			}
			skipped = append(skipped, ViolationSkip{
				File:   e.Name(),
				Reason: strings.Join(types, ", "),
			})
			continue
		}

		sg := strings.TrimSuffix(e.Name(), ".md")
		valid[sg] = string(data)
	}

	return valid, skipped, nil
}
