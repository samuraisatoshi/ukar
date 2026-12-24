// vault-index: walk the Obsidian vault and index its Markdown into the RAG.
//
// Walks <root>/obsidian-vault/**/*.md, skipping .obsidian/ and any hidden
// directory (prefix "."). For each .md file it extracts frontmatter, infers a
// content_type from the top-level vault directory and a domain tag (epic_id →
// card_id → path), derives a title, and builds a document. Each document is then
// expanded via hierarchical chunking — scope-docs into a summary plus one chunk
// per H2 section, daily-notes dropped, everything else a single full chunk. With
// --dry-run it lists the chunks that would be indexed; otherwise it POSTs them in
// batches to /tools/rag.vault-index on the local ukar-core.
//
// Usage:
//
//	go run -mod=mod ./scripts/vault-index [--root <repo-root>] [--addr <ukar-core>] [--dry-run] [--batch <n>]
package main

import (
	"flag"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// defaultVaultDir is the vault root relative to the repo root, used when no
// --vault-rel override is given (CD-WORKSPACE-VAULTREL-FIELD: a workspace may
// register a different VaultRel when its vault lives at a non-default path).
const defaultVaultDir = "obsidian-vault"

// contentTypeByDir maps a top-level vault directory to a content_type tag.
// Paths whose top segment is absent here fall back to "note".
var contentTypeByDir = map[string]string{
	"12-Scope-Docs":       "scope-doc",
	"11-Domain-Reference": "domain-ref",
	"13-Formal-Specs":     "formal-spec",
	"09-Dashboards":       "dashboard",
	"cards":               "card",
	"architecture":        "architecture",
	"patterns":            "pattern",
	"tool-reference":      "tool-ref",
	"handoffs":            "handoff",
	"Ideas":               "idea",
	"KB":                  "kb-entry",
}

// document is the RAG index payload for a single vault file.
type document struct {
	ID       string            `json:"id"`
	Source   string            `json:"source"`
	Text     string            `json:"text"`
	Metadata map[string]string `json:"metadata"`
}

func main() {
	root := flag.String("root", ".", "repo root")
	addr := flag.String("addr", envOrDefault("UKAR_ADDR", "127.0.0.1:6583"), "ukar-core address")
	dryRun := flag.Bool("dry-run", false, "list files without indexing")
	batch := flag.Int("batch", 20, "documents per index request")
	files := flag.String("files", "", "comma-separated vault-relative paths for delta reindex (skips full walk)")
	workspace := flag.String("workspace", envOrDefault("UKAR_WORKSPACE", "UKAR"), "workspace ID for vault namespace scoping")
	vaultRel := flag.String("vault-rel", defaultVaultDir, "vault path relative to root (workspace VaultRel override)")
	flag.Parse()

	if *batch < 1 {
		fatalf("--batch must be >= 1")
	}

	var docs []document
	var err error
	if *files != "" {
		docs, err = walkFiles(*root, *vaultRel, strings.Split(*files, ","))
	} else {
		docs, err = walkVault(*root, *vaultRel)
	}
	if err != nil {
		fatalf("walk vault: %v", err)
	}
	fmt.Printf("vault-index: %d documents found\n", len(docs))

	if *dryRun {
		for _, d := range docs {
			fmt.Printf("  %-60s [%s/%s] chunk_type=%s\n",
				d.ID, d.Metadata["domain"], d.Metadata["content_type"], d.Metadata["chunk_type"])
		}
		return
	}

	// Validate the loopback address up front and rebuild it from a hardcoded
	// literal + validated port so the raw CLI string never reaches the indexer
	// (CWE-918 prevention; same contract as scripts/entropy-scan).
	port, err := resolveLoopbackAddr(*addr)
	if err != nil {
		fatalf("%v", err)
	}
	indexAddr := "127.0.0.1:" + strconv.Itoa(port)

	total := 0
	for i := 0; i < len(docs); i += *batch {
		end := min(i+*batch, len(docs))
		n, err := indexBatch(indexAddr, *workspace, docs[i:end])
		if err != nil {
			fatalf("index batch [%d:%d]: %v", i, end, err)
		}
		total += n
		fmt.Printf("  indexed %d/%d\n", end, len(docs))
	}
	fmt.Printf("vault-index: %d documents indexed\n", total)
}

// walkVault walks <root>/obsidian-vault, skipping hidden directories (prefix
// "." — notably .obsidian/), and builds a document for every *.md file.
func walkVault(root, vaultRel string) ([]document, error) {
	base := filepath.Join(root, vaultRel)
	var docs []document
	err := filepath.WalkDir(base, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			// The vault root itself is never dot-prefixed; skip any other
			// hidden directory wholesale (.obsidian, .trash, .git, ...).
			if path != base && strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".md") {
			return nil
		}
		doc, front, body, derr := buildDocument(base, path)
		if derr != nil {
			fmt.Fprintf(os.Stderr, "WARN: skip %s: %v\n", path, derr)
			return nil
		}
		// Expand each file into one or more chunks (scope-docs → summary +
		// per-section; daily-notes → nil, skipped silently; others → 1 full).
		chunks := chunkDocument(doc, doc.Metadata["content_type"], front, body)
		if len(chunks) > 0 {
			docs = append(docs, chunks...)
		}
		return nil
	})
	return docs, err
}

// buildDocument reads a Markdown file and assembles its index document. base is
// the vault root, so IDs and sources are relative to obsidian-vault/ with
// forward slashes. It also returns the parsed frontmatter and the body text so
// the caller can hand them to chunkDocument without re-reading the file.
func buildDocument(base, path string) (document, map[string]string, string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return document{}, nil, "", err
	}
	content := string(raw)

	rel, err := filepath.Rel(base, path)
	if err != nil {
		rel = path
	}
	rel = filepath.ToSlash(rel)

	front := parseFrontmatter(content)
	body := strings.TrimSpace(stripFrontmatter(content))
	ctype := contentTypeForDir(rel)
	title := extractTitle(body, front, rel)

	meta := map[string]string{
		"namespace":    "vault",
		"content_type": ctype,
		"source":       rel,
		"title":        title,
		"domain":       inferDomain(rel, front),
	}
	// Carry through common scope-doc / card frontmatter when present.
	for _, k := range []string{"card_id", "epic_id", "status", "priority"} {
		if v := front[k]; v != "" {
			meta[k] = v
		}
	}

	return document{
		ID:       "vault/" + rel,
		Source:   rel,
		Text:     body,
		Metadata: meta,
	}, front, body, nil
}

// contentTypeForDir infers content_type from the top-level directory of a
// vault-relative path; unknown roots fall back to "note".
func contentTypeForDir(rel string) string {
	top := rel
	if i := strings.IndexByte(rel, '/'); i >= 0 {
		top = rel[:i]
	}
	if ct, ok := contentTypeByDir[top]; ok {
		return ct
	}
	return "note"
}

// extractTitle prefers a frontmatter "title", then the first markdown "# "
// heading in the body, falling back to the filename without its extension.
func extractTitle(body string, front map[string]string, rel string) string {
	if t := front["title"]; t != "" {
		return t
	}
	for _, line := range strings.Split(body, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "# ") {
			return strings.TrimSpace(trimmed[2:])
		}
	}
	return strings.TrimSuffix(filepath.Base(rel), ".md")
}

// resolveLoopbackAddr parses addr as host:port, enforces a loopback host
// (CWE-918 prevention), and returns the validated port. Mirrors the helper in
// scripts/entropy-scan so callers build the URL from a hardcoded literal.
func resolveLoopbackAddr(addr string) (int, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return 0, fmt.Errorf("invalid --addr %q: must be host:port (e.g. 127.0.0.1:6583)", addr)
	}
	portNum, err := strconv.Atoi(port)
	if err != nil {
		return 0, fmt.Errorf("invalid --addr %q: port must be numeric", addr)
	}
	if host == "localhost" {
		host = "127.0.0.1"
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return 0, fmt.Errorf("invalid --addr %q: only loopback addresses or localhost allowed for security", addr)
	}
	if !ip.IsLoopback() {
		return 0, fmt.Errorf("invalid --addr %q: only loopback addresses allowed for security (127.x.x.x, ::1)", addr)
	}
	return portNum, nil
}

func envOrDefault(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// walkFiles builds chunks for a specific set of vault-relative paths (delta mode).
// Paths that don't exist are silently skipped (file may have been deleted).
func walkFiles(root, vaultRel string, relPaths []string) ([]document, error) {
	base := filepath.Join(root, vaultRel)
	var docs []document
	for _, rel := range relPaths {
		rel = strings.TrimSpace(filepath.ToSlash(rel))
		if rel == "" {
			continue
		}
		abs := filepath.Join(base, filepath.FromSlash(rel))
		if _, err := os.Stat(abs); err != nil {
			fmt.Fprintf(os.Stderr, "WARN: skip %s: %v\n", rel, err)
			continue
		}
		doc, front, body, err := buildDocument(base, abs)
		if err != nil {
			fmt.Fprintf(os.Stderr, "WARN: skip %s: %v\n", rel, err)
			continue
		}
		chunks := chunkDocument(doc, doc.Metadata["content_type"], front, body)
		if len(chunks) > 0 {
			docs = append(docs, chunks...)
		}
	}
	return docs, nil
}

func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "error: "+format+"\n", args...)
	os.Exit(1)
}
