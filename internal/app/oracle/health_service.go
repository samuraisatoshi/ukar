// Package oracle — health_service.go
// HealthService compares oracle guide files on disk against chunks indexed in
// the RAG oracle namespace, surfacing three issue types: orphan (indexed but
// no file), missing (file but not indexed), and stale (file newer than index).
package oracle

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// OracleIndexReader is the narrow port HealthService uses to query the RAG index.
// *postgres.PgOracleStore satisfies this interface without needing to declare it.
type OracleIndexReader interface {
	ListOracleGuides(ctx context.Context) (map[string]time.Time, error)
}

// IssueType classifies a parity problem between disk and RAG.
type IssueType string

const (
	IssueOrphan  IssueType = "orphan"  // chunk indexed, no file on disk
	IssueMissing IssueType = "missing" // file on disk, never indexed
	IssueStale   IssueType = "stale"   // file modified after last index run
)

// HealthIssue describes one parity problem.
type HealthIssue struct {
	Type   IssueType `json:"type"`
	Path   string    `json:"path"`
	DocID  string    `json:"doc_id,omitempty"`
	Detail string    `json:"detail"`
}

// HealthCoverage summarises the coverage state.
type HealthCoverage struct {
	TotalFiles int            `json:"total_files"`
	TotalDocs  int            `json:"total_docs"` // distinct source_guides indexed
	ByDomain   map[string]int `json:"by_domain"`  // domain → file count on disk
}

// HealthReport is the structured output of a health check run.
type HealthReport struct {
	Healthy  bool           `json:"healthy"`
	Coverage HealthCoverage `json:"coverage"`
	Issues   []HealthIssue  `json:"issues"`
}

// HealthService checks parity between oracle guides on disk and the RAG index.
type HealthService struct {
	guidesDir   string
	indexReader OracleIndexReader
}

// NewHealthService constructs a HealthService.
// guidesDir falls back to $UKAR_ORACLE_GUIDES_PATH or docs/oracle-guides/ (cwd).
func NewHealthService(guidesDir string, indexReader OracleIndexReader) *HealthService {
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
	return &HealthService{guidesDir: guidesDir, indexReader: indexReader}
}

// Check runs a full parity check and returns a HealthReport.
func (s *HealthService) Check(ctx context.Context) (HealthReport, error) {
	// 1. Disk files → map[sourceGuide]modTime
	diskFiles, err := s.readDiskGuides()
	if err != nil {
		return HealthReport{}, fmt.Errorf("oracle.health: read disk: %w", err)
	}

	// 2. RAG index → map[sourceGuide]indexedAt
	indexed, err := s.indexReader.ListOracleGuides(ctx)
	if err != nil {
		return HealthReport{}, fmt.Errorf("oracle.health: read index: %w", err)
	}

	// 3. Build issues.
	var issues []HealthIssue

	// Orphans: in RAG but not on disk.
	for sg, indexedAt := range indexed {
		if _, ok := diskFiles[sg]; !ok {
			issues = append(issues, HealthIssue{
				Type:   IssueOrphan,
				Path:   sg + ".md",
				Detail: fmt.Sprintf("indexed at %s, no file found on disk", indexedAt.Format(time.RFC3339)),
			})
		}
	}

	// Missing or stale: on disk but not indexed, or disk newer than index.
	byDomain := make(map[string]int)
	for sg, info := range diskFiles {
		domain := info.domain
		if domain == "" {
			domain = "unknown"
		}
		byDomain[domain]++

		indexedAt, ok := indexed[sg]
		if !ok {
			issues = append(issues, HealthIssue{
				Type:   IssueMissing,
				Path:   sg + ".md",
				Detail: "file exists on disk but has never been indexed",
			})
			continue
		}
		if info.modTime.After(indexedAt) {
			issues = append(issues, HealthIssue{
				Type:   IssueStale,
				Path:   sg + ".md",
				Detail: fmt.Sprintf("file modified %s, last indexed %s", info.modTime.Format(time.RFC3339), indexedAt.Format(time.RFC3339)),
			})
		}
	}

	if issues == nil {
		issues = []HealthIssue{}
	}
	return HealthReport{
		Healthy: len(issues) == 0,
		Coverage: HealthCoverage{
			TotalFiles: len(diskFiles),
			TotalDocs:  len(indexed),
			ByDomain:   byDomain,
		},
		Issues: issues,
	}, nil
}

type diskGuideInfo struct {
	modTime time.Time
	domain  string
}

func (s *HealthService) readDiskGuides() (map[string]diskGuideInfo, error) {
	entries, err := os.ReadDir(s.guidesDir)
	if err != nil {
		if os.IsNotExist(err) {
			return map[string]diskGuideInfo{}, nil
		}
		return nil, err
	}

	result := make(map[string]diskGuideInfo)
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		sg := strings.TrimSuffix(e.Name(), ".md")

		// Parse domain from frontmatter for coverage reporting.
		domain := ""
		if data, readErr := os.ReadFile(filepath.Join(s.guidesDir, e.Name())); readErr == nil {
			lines := strings.Split(string(data), "\n")
			fm, _ := parseFrontmatter(lines)
			domain = fm.domain
		}

		result[sg] = diskGuideInfo{modTime: info.ModTime(), domain: domain}
	}
	return result, nil
}
