package dmapp

import (
	"context"
	"fmt"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

const defaultSearchK = 10

// RAGSearchService performs sanitised, workspace-scoped semantic search over
// the indexed domainmap entity corpus via the RAGQueryPort secondary port.
type RAGSearchService struct {
	port domainmap.RAGQueryPort
}

// NewRAGSearchService constructs a RAGSearchService backed by port.
func NewRAGSearchService(port domainmap.RAGQueryPort) *RAGSearchService {
	return &RAGSearchService{port: port}
}

// Search sanitises query, then delegates to the port for workspace-filtered
// similarity search. Returns an empty slice (not an error) when there are no
// matches. Propagates ErrEmptyQuery and ErrQueryInjection from SanitizeRAGQuery.
func (s *RAGSearchService) Search(
	ctx context.Context,
	workspaceID, query string,
	k int,
) ([]domainmap.DomainMapSearchResult, error) {
	if k <= 0 {
		k = defaultSearchK
	}
	sanitized, err := domainmap.SanitizeRAGQuery(query)
	if err != nil {
		return nil, err
	}
	results, err := s.port.QueryByWorkspace(ctx, sanitized, workspaceID, k)
	if err != nil {
		return nil, fmt.Errorf("domainmap rag-search: %w", err)
	}
	return results, nil
}
