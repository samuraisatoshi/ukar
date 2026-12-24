//go:build ignore

// oracle-embedding-benchmark.go — CD-684 T01
// Formal benchmark: compares embeddinggemma vs nomic-embed-text on oracle docs.
// In-memory index — does NOT touch the production database.
//
// Usage: go run -mod=mod scripts/oracle-embedding-benchmark.go
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const ollamaBase = "http://localhost:11434"

var models = []string{
	"embeddinggemma:latest",
	"nomic-embed-text:latest",
}

// queries: representative oracle queries covering all tool domains.
var queries = []struct {
	query    string
	expected string // substring expected in rank-1 chunk
}{
	{"como criar um card no kanban", "card-create"},
	{"grooming e validação de acceptance criteria", "grooming"},
	{"como fazer um commit e push para o ADO", "git"},
	{"registrar workspace novo no UKAR", "workspace.register"},
	{"busca semântica no RAG oracle", "rag.oracle"},
	{"como mover card para doing", "card-move"},
	{"sprint create e activate", "sprint"},
	{"cardtask dispatch para teammate", "cardtask"},
	{"file.read path relativo ao workspace", "file.read"},
	{"healthcheck do sistema UKAR", "healthcheck"},
	{"como criar um PR no Azure DevOps", "azure-pr"},
	{"domainmap analyze no workspace", "domainmap"},
	{"vault read section de documento", "vault"},
	{"lsp document symbols no arquivo", "lsp"},
	{"como usar rag snippet para busca", "rag-snippet"},
}

type chunk struct {
	source  string
	heading string
	text    string
}

// loadOracleChunks reads all .md files from tool-reference, splits by H2.
func loadOracleChunks(vaultRoot string) []chunk {
	dir := filepath.Join(vaultRoot, "tool-reference")
	entries, err := os.ReadDir(dir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "cannot read %s: %v\n", dir, err)
		return nil
	}
	var chunks []chunk
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		path := filepath.Join(dir, e.Name())
		data, err := os.ReadFile(path) //nolint:gosec
		if err != nil {
			continue
		}
		chunks = append(chunks, splitByH2(string(data), strings.TrimSuffix(e.Name(), ".md"))...)
	}
	return chunks
}

func splitByH2(content, source string) []chunk {
	lines := strings.Split(content, "\n")
	var result []chunk
	var current strings.Builder
	heading := source
	for _, line := range lines {
		if strings.HasPrefix(line, "## ") {
			if current.Len() > 50 {
				result = append(result, chunk{source: source, heading: heading, text: strings.TrimSpace(current.String())})
			}
			heading = strings.TrimPrefix(line, "## ")
			current.Reset()
			current.WriteString(line + "\n")
		} else {
			current.WriteString(line + "\n")
		}
	}
	if current.Len() > 50 {
		result = append(result, chunk{source: source, heading: heading, text: strings.TrimSpace(current.String())})
	}
	return result
}

// embed calls Ollama to get the embedding vector for text.
func embed(model, text string) ([]float32, error) {
	body, _ := json.Marshal(map[string]string{"model": model, "prompt": text})
	resp, err := http.Post(ollamaBase+"/api/embeddings", "application/json", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	var result struct {
		Embedding []float32 `json:"embedding"`
	}
	if err := json.Unmarshal(b, &result); err != nil {
		return nil, err
	}
	return result.Embedding, nil
}

func cosine(a, b []float32) float32 {
	if len(a) != len(b) {
		return 0
	}
	var dot, na, nb float64
	for i := range a {
		dot += float64(a[i]) * float64(b[i])
		na += float64(a[i]) * float64(a[i])
		nb += float64(b[i]) * float64(b[i])
	}
	if na == 0 || nb == 0 {
		return 0
	}
	return float32(dot / (math.Sqrt(na) * math.Sqrt(nb)))
}

type indexedChunk struct {
	chunk
	vec []float32
}

func buildIndex(model string, chunks []chunk) []indexedChunk {
	fmt.Printf("  indexing %d chunks with %s...", len(chunks), model)
	idx := make([]indexedChunk, 0, len(chunks))
	for _, c := range chunks {
		vec, err := embed(model, c.text)
		if err != nil {
			continue
		}
		idx = append(idx, indexedChunk{chunk: c, vec: vec})
	}
	fmt.Printf(" done (%d vectors)\n", len(idx))
	return idx
}

func rank1(idx []indexedChunk, queryVec []float32) (indexedChunk, float32) {
	var best indexedChunk
	var bestScore float32 = -1
	for _, ic := range idx {
		s := cosine(queryVec, ic.vec)
		if s > bestScore {
			bestScore = s
			best = ic
		}
	}
	return best, bestScore
}

func runBenchmark(model string, idx []indexedChunk) (int, []string) {
	hits := 0
	var misses []string
	for _, q := range queries {
		qvec, err := embed(model, q.query)
		if err != nil {
			misses = append(misses, fmt.Sprintf("EMBED_ERR: %s", q.query))
			continue
		}
		top, score := rank1(idx, qvec)
		combined := strings.ToLower(top.source + " " + top.heading + " " + top.text)
		hit := strings.Contains(combined, strings.ToLower(q.expected))
		if hit {
			hits++
		} else {
			misses = append(misses, fmt.Sprintf("✗ q=%q exp=%q got=%q (%.3f)", q.query, q.expected, top.heading, score))
		}
		time.Sleep(50 * time.Millisecond)
	}
	return hits, misses
}

func main() {
	vaultRoot := filepath.Join("obsidian-vault")
	if _, err := os.Stat(vaultRoot); err != nil {
		fmt.Fprintf(os.Stderr, "run from repo root: %v\n", err)
		os.Exit(1)
	}

	fmt.Println("=== Oracle Embedding Formal Benchmark — CD-684 ===")
	fmt.Printf("Corpus: obsidian-vault/tool-reference/\n")
	fmt.Printf("Queries: %d | Metric: rank-1 accuracy\n\n", len(queries))

	chunks := loadOracleChunks(vaultRoot)
	fmt.Printf("Loaded %d chunks from oracle docs\n\n", len(chunks))

	results := make(map[string]struct {
		hits   int
		misses []string
		idx    []indexedChunk
	})

	// Build index + benchmark for each model
	for _, model := range models {
		fmt.Printf("[%s]\n", model)
		idx := buildIndex(model, chunks)
		hits, misses := runBenchmark(model, idx)
		results[model] = struct {
			hits   int
			misses []string
			idx    []indexedChunk
		}{hits, misses, idx}
	}

	// Results table
	fmt.Printf("\n%s\n", strings.Repeat("=", 60))
	fmt.Printf("%-30s  %6s  %s\n", "Model", "Rank-1", "Accuracy")
	fmt.Printf("%s\n", strings.Repeat("-", 60))
	for _, model := range models {
		r := results[model]
		acc := float64(r.hits) / float64(len(queries)) * 100
		fmt.Printf("%-30s  %d/%d    %.1f%%\n", model, r.hits, len(queries), acc)
	}

	// Delta
	r0 := results[models[0]]
	r1 := results[models[1]]
	delta := float64(r1.hits-r0.hits) / float64(len(queries)) * 100
	fmt.Printf("\nDelta (nomic vs embeddinggemma): %+.1fpp\n", delta)
	if delta >= 15 {
		fmt.Printf("RECOMMENDATION: SWITCH — improvement ≥ 15pp justifies full re-index\n")
	} else {
		fmt.Printf("RECOMMENDATION: KEEP embeddinggemma — improvement < 15pp threshold\n")
	}

	// Misses per model
	for _, model := range models {
		r := results[model]
		if len(r.misses) > 0 {
			fmt.Printf("\nMisses [%s]:\n", model)
			for _, m := range r.misses {
				fmt.Printf("  %s\n", m)
			}
		}
	}
}
