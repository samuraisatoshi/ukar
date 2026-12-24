package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// vaultNamespace is the fixed RAG namespace for every vault document. It is the
// discriminator that rag.metadata-search filters on at query time.
const vaultNamespace = "vault"

// httpTimeout bounds every call to ukar-core. A 20-doc batch fans out into one
// embedding call per chunk; with a cold Ollama embedding model right after an
// ukar-core restart the first batch alone can exceed 30s (observed: reindex job
// failed at batch [0:20] with context deadline exceeded, CD-VAULT-CHUNKER-DOCCLASS).
const httpTimeout = 3 * time.Minute

// httpClient is reused across all postJSON calls to enable HTTP keep-alive
// and avoid a new TCP handshake per batch.
var httpClient = &http.Client{Timeout: httpTimeout}

// indexResponse mirrors ukar-core's ragIndexResp ({"indexed": N, ...}).
type indexResponse struct {
	Indexed int `json:"indexed"`
}

// searchResponse mirrors ukar-core's ragSearchResp ({"results": [...]}).
type searchResponse struct {
	Results []map[string]any `json:"results"`
}

// indexBatch POSTs docs to http://<addr>/tools/rag.vault-index scoped to
// workspaceID via X-Ukar-Workspace header (EP-080: workspace×namespace
// isolation). An empty batch is a no-op. Non-200 responses surface the
// error — no silent fallback.
func indexBatch(addr, workspaceID string, docs []document) (int, error) {
	if len(docs) == 0 {
		return 0, nil
	}

	payload, err := json.Marshal(map[string]any{"documents": docs})
	if err != nil {
		return 0, fmt.Errorf("marshal documents: %w", err)
	}

	var out indexResponse
	if err := postJSONToVault(addr, workspaceID, payload, &out); err != nil {
		return 0, err
	}
	return out.Indexed, nil
}

// searchVault queries http://<addr>/tools/rag.metadata-search filtered to
// namespace=vault and returns the raw result objects. Used by the smoke test
// (AC6) to prove vault docs are searchable; not part of the main index flow.
func searchVault(addr, query string, k int) ([]map[string]any, error) {
	payload, err := json.Marshal(map[string]any{
		"query":   query,
		"k":       k,
		"filters": map[string]string{"namespace": vaultNamespace},
	})
	if err != nil {
		return nil, fmt.Errorf("marshal query: %w", err)
	}

	var out searchResponse
	if err := postJSON(addr, "/tools/rag.metadata-search", payload, &out); err != nil {
		return nil, err
	}
	return out.Results, nil
}

// postJSONToVault sends payload to /tools/rag.vault-index with the
// X-Ukar-Workspace header set to workspaceID for workspace-scoped indexing.
func postJSONToVault(addr, workspaceID string, payload []byte, v any) error {
	url := fmt.Sprintf("http://%s/tools/rag.vault-index", addr)
	ctx, cancel := context.WithTimeout(context.Background(), httpTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("build request rag.vault-index: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Ukar-Workspace", workspaceID)

	resp, err := httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("post rag.vault-index: %w", err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("read rag.vault-index response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("rag.vault-index returned %d: %s", resp.StatusCode, string(raw))
	}
	return json.Unmarshal(raw, v)
}

// postJSON sends payload as application/json to http://<addr><path>, decoding a
// 200 response body into v. Non-200 responses surface the status and body so
// failures are diagnosable rather than swallowed.
func postJSON(addr, path string, payload []byte, v any) error {
	url := fmt.Sprintf("http://%s%s", addr, path)
	ctx, cancel := context.WithTimeout(context.Background(), httpTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("build request %s: %w", path, err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("post %s: %w", path, err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("read %s response: %w", path, err)
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s returned %d: %s", path, resp.StatusCode, string(raw))
	}
	if err := json.Unmarshal(raw, v); err != nil {
		return fmt.Errorf("decode %s response: %w", path, err)
	}
	return nil
}
