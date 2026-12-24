// Package ragapp implements the RAG application service that wires together a
// Chunker, an Embedder, and a VectorStore into Index and Search operations.
// It depends only on domain ports; no concrete infrastructure is imported here.
//
// Layering: internal/domain/* (ports) → internal/app/rag (use-case) → wire in
// composition root. This package MUST NOT import internal/infra.
package ragapp

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/inference"
	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
	"github.com/samuraisatoshi/ukar/internal/domain/vector"
)

// Reserved metadata keys injected into each stored vector.Embedding.
// They carry the chunk payload so it can be reconstructed at search time
// without a separate database lookup.
const (
	metaText       = "_text"
	metaDocID      = "_docId"
	metaIndex      = "_index"
	metaEntityFQN  = "_entity_fqn"
	metaKind       = "_kind"
	metaBoundedCtx = "_bounded_ctx"
	metaCalls      = "_calls"
	metaCalledBy   = "_called_by"
)

// Service orchestrates the RAG pipeline: chunking, embedding, and vector
// storage. It is the single application-layer use case that wires the
// domain ports together.
type Service struct {
	chunker         domrag.Chunker
	oracleChunker   domrag.Chunker // optional: used by IndexOracle; falls back to chunker
	contractChunker domrag.Chunker // optional: used by IndexContract (service_contract.go); falls back to chunker
	vaultChunker    domrag.Chunker // optional: used by IndexVault (CD-VAULT-CHUNKER-DOCCLASS); falls back to chunker
	embedder        inference.Embedder
	store           vector.VectorStore
	oracleStore     vector.OracleStore // dedicated store for oracle — no workspace_id
}

// NewService constructs a Service with the provided domain-port implementations.
// All three dependencies are required; passing nil causes a nil-pointer panic
// at the first operation (fail-fast, no silent corruption).
func NewService(c domrag.Chunker, e inference.Embedder, s vector.VectorStore) *Service {
	return &Service{chunker: c, embedder: e, store: s}
}

// WithOracleChunker sets a specialised chunker for oracle documents.
// Call after NewService to override the default chunker for IndexOracle.
func (s *Service) WithOracleChunker(c domrag.Chunker) *Service {
	s.oracleChunker = c
	return s
}

// WithOracleStore sets the dedicated oracle vector store.
// Must be called before IndexOracle or SearchOracle; omitting it causes a
// nil-pointer panic at first oracle operation (fail-fast).
func (s *Service) WithOracleStore(os vector.OracleStore) *Service {
	s.oracleStore = os
	return s
}

// WithVaultChunker sets a specialised chunker for vault documents — call after
// NewService to override the default chunker for IndexVault. Derives doc_class
// (+ card_id/epic_id from frontmatter) per CD-VAULT-CHUNKER-DOCCLASS.
func (s *Service) WithVaultChunker(c domrag.Chunker) *Service {
	s.vaultChunker = c
	return s
}

// WithContractChunker is defined in service_contract.go, alongside
// IndexContract/SearchContract (EP-CONTRACT-GOV F1) — kept in a sibling file
// to keep this file under the 550-line limit.

// Index chunks each document, embeds every chunk, and upserts the resulting
// embeddings into the vector store. Documents whose chunker returns an empty
// slice are silently skipped (consistent with the Chunker contract for empty
// text). Errors from Embed or Upsert abort the call immediately.
func (s *Service) Index(ctx context.Context, docs ...domrag.Document) error {
	for _, doc := range docs {
		chunks := s.chunker.Chunk(doc)
		if len(chunks) == 0 {
			continue
		}

		embs := make([]vector.Embedding, 0, len(chunks))
		for _, chunk := range chunks {
			vec, err := s.embedder.Embed(ctx, chunk.Text)
			if err != nil {
				return fmt.Errorf("ragapp: embed chunk %q: %w", chunk.ID, err)
			}
			embs = append(embs, vector.Embedding{
				ID:        chunk.ID,
				Namespace: "code",
				Vector:    vec,
				Metadata:  pack(chunk),
			})
		}

		if err := s.store.Upsert(ctx, embs...); err != nil {
			return fmt.Errorf("ragapp: upsert doc %q: %w", doc.ID, err)
		}
	}
	return nil
}

// IndexChunks embeds and stores pre-built chunks that already carry topological
// metadata (EntityFQN, Kind, BoundedContext, Calls, CalledBy). Callers that
// perform their own chunking (e.g. domainmap_analyze integration) use this
// instead of Index to bypass the internal Chunker.
func (s *Service) IndexChunks(ctx context.Context, chunks ...domrag.Chunk) error {
	if len(chunks) == 0 {
		return nil
	}
	embs := make([]vector.Embedding, 0, len(chunks))
	for _, chunk := range chunks {
		vec, err := s.embedder.Embed(ctx, chunk.Text)
		if err != nil {
			return fmt.Errorf("ragapp: embed chunk %q: %w", chunk.ID, err)
		}
		embs = append(embs, vector.Embedding{
			ID:        chunk.ID,
			Namespace: "code",
			Vector:    vec,
			Metadata:  pack(chunk),
		})
	}
	if err := s.store.Upsert(ctx, embs...); err != nil {
		return fmt.Errorf("ragapp: upsert chunks: %w", err)
	}
	return nil
}

// Search embeds query and returns the top-k results from the vector store,
// reconstructing Chunk values from the stored metadata.  Reserved keys
// (_text, _docId, _index) are stripped from the returned Chunk.Metadata so
// callers only see the original document-level metadata.
//
// Returns domrag.ErrEmptyText when query is the empty string.
func (s *Service) Search(ctx context.Context, query string, k int) ([]domrag.Result, error) {
	if query == "" {
		return nil, domrag.ErrEmptyText
	}

	vec, err := s.embedder.Embed(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("ragapp: embed query: %w", err)
	}

	// RAG is the global (non-tenant) store: workspace "" (the column default).
	matches, err := s.store.Search(ctx, "", vec, k)
	if err != nil {
		return nil, fmt.Errorf("ragapp: vector search: %w", err)
	}

	results := make([]domrag.Result, 0, len(matches))
	for _, m := range matches {
		results = append(results, domrag.Result{
			Chunk: unpack(m),
			Score: m.Score,
		})
	}
	return results, nil
}

// pack builds the metadata map for a vector.Embedding from a Chunk.
// It copies chunk.Metadata (nil-safe), injects the reserved text/id/index keys,
// and serializes any topological enrichment fields when present.
func pack(chunk domrag.Chunk) map[string]string {
	meta := make(map[string]string, len(chunk.Metadata)+8)
	for k, v := range chunk.Metadata {
		meta[k] = v
	}
	meta[metaText] = chunk.Text
	meta[metaDocID] = chunk.DocID
	meta[metaIndex] = strconv.Itoa(chunk.Index)
	if chunk.EntityFQN != "" {
		meta[metaEntityFQN] = chunk.EntityFQN
	}
	if chunk.Kind != "" {
		meta[metaKind] = chunk.Kind
	}
	if chunk.BoundedContext != "" {
		meta[metaBoundedCtx] = chunk.BoundedContext
	}
	if len(chunk.Calls) > 0 {
		if b, err := json.Marshal(chunk.Calls); err == nil {
			meta[metaCalls] = string(b)
		}
	}
	if len(chunk.CalledBy) > 0 {
		if b, err := json.Marshal(chunk.CalledBy); err == nil {
			meta[metaCalledBy] = string(b)
		}
	}
	return meta
}

// reservedKeys is the set of metadata keys stripped from user-visible Chunk.Metadata.
var reservedKeys = map[string]bool{
	metaText: true, metaDocID: true, metaIndex: true,
	metaEntityFQN: true, metaKind: true, metaBoundedCtx: true,
	metaCalls: true, metaCalledBy: true,
}

// ChunkFromMatch rebuilds the domrag.Chunk a stored vector.Match holds (text included).
func ChunkFromMatch(m vector.Match) domrag.Chunk { return unpack(m) }

// unpack reconstructs a domrag.Chunk from a vector.Match.
// Reserved keys are stripped from Chunk.Metadata; topological fields are
// restored to their typed struct fields.
func unpack(m vector.Match) domrag.Chunk {
	idx, _ := strconv.Atoi(m.Metadata[metaIndex])

	userMeta := make(map[string]string, len(m.Metadata))
	for k, v := range m.Metadata {
		if !reservedKeys[k] {
			userMeta[k] = v
		}
	}

	chunk := domrag.Chunk{
		ID:             m.ID,
		DocID:          m.Metadata[metaDocID],
		Index:          idx,
		Text:           m.Metadata[metaText],
		Metadata:       userMeta,
		EntityFQN:      m.Metadata[metaEntityFQN],
		Kind:           m.Metadata[metaKind],
		BoundedContext: m.Metadata[metaBoundedCtx],
	}
	if raw := m.Metadata[metaCalls]; raw != "" {
		_ = json.Unmarshal([]byte(raw), &chunk.Calls)
	}
	if raw := m.Metadata[metaCalledBy]; raw != "" {
		_ = json.Unmarshal([]byte(raw), &chunk.CalledBy)
	}
	return chunk
}

// SearchOracle embeds query and returns top-k chunks from the oracle store.
func (s *Service) SearchOracle(ctx context.Context, query string, k int) ([]domrag.Result, error) {
	if query == "" {
		return nil, domrag.ErrEmptyText
	}
	vec, err := s.embedder.Embed(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("ragapp: embed oracle query: %w", err)
	}
	// Fetch a wide candidate pool so the lexical boost (CD-1167) can promote a
	// tool-owning guide even when weak pure-cosine ranks it far below k (e.g. a
	// natural-language query that names a tool only in passing).
	pool := k * 10
	if pool < 50 {
		pool = 50
	}
	matches, err := s.oracleStore.SearchOracle(ctx, vec, pool)
	if err != nil {
		return nil, fmt.Errorf("ragapp: oracle vector search: %w", err)
	}
	qTokens := tokenSet(normalizeOracleTokens(query))
	results := make([]domrag.Result, 0, len(matches))
	for _, m := range matches {
		results = append(results, domrag.Result{Chunk: unpack(m), Score: m.Score + oracleKeywordBoost(qTokens, m.Metadata)})
	}
	sort.SliceStable(results, func(i, j int) bool { return results[i].Score > results[j].Score })
	if len(results) > k {
		results = results[:k]
	}
	return results, nil
}

// SearchVault embeds query and returns top-k chunks from the vault namespace of
// the given workspace. workspaceID must match the workspace used during indexing
// (e.g. "UKAR"). SearchInWorkspace ensures the top-k cut
// is applied AFTER the workspace×namespace filter so vault results are never
// crowded out by code-entity chunks from the global store.
func (s *Service) SearchVault(ctx context.Context, workspaceID, query string, k int) ([]domrag.Result, error) {
	if query == "" {
		return nil, domrag.ErrEmptyText
	}
	vec, err := s.embedder.Embed(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("ragapp: embed vault query: %w", err)
	}
	matches, err := s.store.SearchInWorkspace(ctx, workspaceID, "vault", vec, k)
	if err != nil {
		return nil, fmt.Errorf("ragapp: vault vector search: %w", err)
	}
	results := make([]domrag.Result, 0, len(matches))
	for _, m := range matches {
		results = append(results, domrag.Result{Chunk: unpack(m), Score: m.Score})
	}
	return results, nil
}

// IndexVault chunks, embeds, and stores docs in the vault namespace of
// workspaceID. Each workspace has its own vault partition — docs from
// workspace A are never visible in workspace B's vault searches.
// Uses vaultChunker when set (VaultChunker derives doc_class + card_id/epic_id,
// CD-VAULT-CHUNKER-DOCCLASS), otherwise falls back to the default chunker.
func (s *Service) IndexVault(ctx context.Context, workspaceID string, docs ...domrag.Document) error {
	c := s.chunker
	if s.vaultChunker != nil {
		c = s.vaultChunker
	}
	return s.indexWithChunkerNS(ctx, c, workspaceID, "vault", docs...)
}

// IndexOracle chunks, embeds, and stores docs in the dedicated oracle store.
// Oracle docs are globally shared — they contain governance and pattern documentation.
// Uses oracleChunker when set (e.g. OracleChunker for tool-section splitting),
// otherwise falls back to the default chunker.
func (s *Service) IndexOracle(ctx context.Context, docs ...domrag.Document) error {
	c := s.chunker
	if s.oracleChunker != nil {
		c = s.oracleChunker
	}
	var allChunks []domrag.Chunk
	for _, d := range docs {
		allChunks = append(allChunks, c.Chunk(d)...)
	}
	if len(allChunks) == 0 {
		return nil
	}
	items, err := embedChunksBatched(ctx, s.embedder, allChunks, func(ch domrag.Chunk, vec []float32) vector.Embedding {
		return vector.Embedding{ID: ch.ID, Namespace: "oracle", Vector: vec, Metadata: pack(ch)}
	})
	if err != nil {
		return err
	}
	return s.oracleStore.UpsertOracle(ctx, items...)
}

// IndexFiles indexes a file's content into namespace=files using a line-window
// chunker (50 LOC, overlap 10). It reads the file from disk, chunks it with
// line_start/line_end metadata, embeds each chunk, and upserts into the store.
// Callers use this for files without mature LSP coverage.
func (s *Service) IndexFiles(ctx context.Context, workspaceID, filePath string) error {
	content, err := os.ReadFile(filePath) //nolint:gosec
	if err != nil {
		return fmt.Errorf("ragapp: read file %q: %w", filePath, err)
	}

	relPath := filePath
	doc := domrag.Document{
		ID:     "file:" + relPath,
		Source: relPath,
		Text:   string(content),
		Metadata: map[string]string{
			"source": relPath,
		},
	}

	// Use inline line-window chunking: 50 LOC, overlap 10.
	const lineWindow = 50
	const lineOverlap = 10
	lines := strings.Split(doc.Text, "\n")
	total := len(lines)
	step := lineWindow - lineOverlap
	if step <= 0 {
		step = 1
	}

	var embs []vector.Embedding
	idx := 0
	for start := 0; start < total; start += step {
		end := start + lineWindow
		if end > total {
			end = total
		}
		text := strings.TrimSpace(strings.Join(lines[start:end], "\n"))
		if text == "" {
			idx++
			continue
		}
		vec, embedErr := s.embedder.Embed(ctx, text)
		if embedErr != nil {
			return fmt.Errorf("ragapp: embed file chunk: %w", embedErr)
		}
		meta := map[string]string{
			"source":     relPath,
			"line_start": strconv.Itoa(start + 1),
			"line_end":   strconv.Itoa(end),
			metaText:     text,
			metaDocID:    doc.ID,
			metaIndex:    strconv.Itoa(idx),
		}
		embs = append(embs, vector.Embedding{
			ID:          doc.ID + "#" + strconv.Itoa(idx),
			WorkspaceID: workspaceID,
			Namespace:   "files",
			Vector:      vec,
			Metadata:    meta,
		})
		idx++
	}
	if len(embs) == 0 {
		return nil
	}
	return s.store.Upsert(ctx, embs...)
}

// SearchByFile returns chunks from the given file path most similar to query,
// filtering by metadata["source"]==path after a broad vector search. It also
// performs a freshness check comparing the file's mtime to indexed_at.
func (s *Service) SearchByFile(ctx context.Context, workspaceID, path, query string, k int) ([]domrag.Result, time.Time, bool, error) {
	if query == "" {
		return nil, time.Time{}, false, domrag.ErrEmptyText
	}
	if k <= 0 {
		k = 10
	}

	vec, err := s.embedder.Embed(ctx, query)
	if err != nil {
		return nil, time.Time{}, false, fmt.Errorf("ragapp: embed query: %w", err)
	}

	var results []domrag.Result
	if hs, ok := s.store.(vector.HybridSearcher); ok {
		matches, ferr := hs.SearchFiltered(ctx, workspaceID, "code", path, vec, k)
		if ferr != nil {
			return nil, time.Time{}, false, fmt.Errorf("ragapp: search by file: %w", ferr)
		}
		for _, m := range matches {
			results = append(results, domrag.Result{Chunk: unpack(m), Score: m.Score})
		}
		if len(results) == 0 {
			if filesMatches, filesErr := hs.SearchFiltered(ctx, workspaceID, "files", path, vec, k); filesErr == nil {
				for _, m := range filesMatches {
					results = append(results, domrag.Result{Chunk: unpack(m), Score: m.Score})
				}
			}
		}
	} else {
		// Broad search in namespace=code — filter in memory by source path.
		matches, err := s.store.SearchInWorkspace(ctx, workspaceID, "code", vec, 200)
		if err != nil {
			return nil, time.Time{}, false, fmt.Errorf("ragapp: search by file: %w", err)
		}
		for _, m := range matches {
			if m.Metadata["source"] != path {
				continue
			}
			results = append(results, domrag.Result{Chunk: unpack(m), Score: m.Score})
			if len(results) >= k {
				break
			}
		}
		// Fallback to namespace=files when code namespace has no results for this path.
		if len(results) == 0 {
			filesMatches, filesErr := s.store.SearchInWorkspace(ctx, workspaceID, "files", vec, 200)
			if filesErr == nil {
				for _, m := range filesMatches {
					if m.Metadata["source"] != path {
						continue
					}
					results = append(results, domrag.Result{Chunk: unpack(m), Score: m.Score})
					if len(results) >= k {
						break
					}
				}
			}
		}
	}

	if results == nil {
		results = []domrag.Result{}
	}

	// Freshness check.
	indexedAt, ok, err := s.store.LatestIndexedAt(ctx, workspaceID, "code", path)
	if err != nil {
		return nil, time.Time{}, false, fmt.Errorf("ragapp: latest indexed_at: %w", err)
	}

	var stale bool
	if !ok {
		stale = true // file not indexed at all
	} else if info, statErr := os.Stat(path); statErr == nil {
		stale = info.ModTime().After(indexedAt)
	}

	return results, indexedAt, stale, nil
}

// indexWithChunkerNS is like indexWithWorkspaceNS but accepts an explicit
// chunker. See embedBatchSize/embedChunksBatched for why embeds are batched
// (EP-118 W5, CD-VAULT-REINDEX-EOF-DIAGNOSE).
func (s *Service) indexWithChunkerNS(ctx context.Context, c domrag.Chunker, workspaceID, namespace string, docs ...domrag.Document) error {
	var allChunks []domrag.Chunk
	for _, d := range docs {
		allChunks = append(allChunks, c.Chunk(d)...)
	}
	if len(allChunks) == 0 {
		return nil
	}
	items, err := embedChunksBatched(ctx, s.embedder, allChunks, func(ch domrag.Chunk, vec []float32) vector.Embedding {
		return vector.Embedding{ID: ch.ID, WorkspaceID: workspaceID, Namespace: namespace, Vector: vec, Metadata: pack(ch)}
	})
	if err != nil {
		return err
	}
	if len(items) == 0 {
		return nil
	}
	return s.store.Upsert(ctx, items...)
}
