// Package lsp — workspace_session.go
// WorkspaceSession manages the lifecycle of a single language server process:
// start → initialize handshake → one or more requests → shutdown.
// Each session is single-use; create a new one per extraction run.
package lsp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os/exec"
	"strings"
	"time"
)

// initializeParams is the LSP Initialize request payload.
type initializeParams struct {
	ProcessID    *int           `json:"processId"`
	RootURI      string         `json:"rootUri"`
	Capabilities map[string]any `json:"capabilities"`
}

// initializeResult is the server's response to Initialize.
type initializeResult struct {
	Capabilities map[string]any `json:"capabilities"`
}

// symbolParams is used for workspace/symbol requests.
type symbolParams struct {
	Query string `json:"query"`
}

// documentSymbolParams is used for textDocument/documentSymbol requests.
type documentSymbolParams struct {
	TextDocument textDocumentIdentifier `json:"textDocument"`
}

type textDocumentIdentifier struct {
	URI string `json:"uri"`
}

// referencesParams is used for textDocument/references requests.
type referencesParams struct {
	TextDocument textDocumentIdentifier `json:"textDocument"`
	Position     position               `json:"position"`
	Context      referenceContext       `json:"context"`
}

type referenceContext struct {
	IncludeDeclaration bool `json:"includeDeclaration"`
}

// definitionParams is used for textDocument/definition requests.
type definitionParams struct {
	TextDocument textDocumentIdentifier `json:"textDocument"`
	Position     position               `json:"position"`
}

type position struct {
	Line      int `json:"line"`
	Character int `json:"character"`
}

// lspLocation is a file+range returned by references and definition.
type lspLocation struct {
	URI   string   `json:"uri"`
	Range lspRange `json:"range"`
}

type lspRange struct {
	Start position `json:"start"`
	End   position `json:"end"`
}

// lspSymbolInfo is returned by workspace/symbol.
type lspSymbolInfo struct {
	Name     string      `json:"name"`
	Kind     int         `json:"kind"`
	Location lspLocation `json:"location"`
}

// lspDocSymbol is returned by textDocument/documentSymbol.
type lspDocSymbol struct {
	Name           string   `json:"name"`
	Kind           int      `json:"kind"`
	Range          lspRange `json:"range"`
	SelectionRange lspRange `json:"selectionRange"`
}

// lspKindMap maps LSP SymbolKind integers to our domain SymbolKind strings.
// https://microsoft.github.io/language-server-protocol/specifications/lsp/3.17/specification/#symbolKind
var lspKindMap = map[int]SymbolKind{
	1:  SymbolKindPackage,   // File
	2:  SymbolKindPackage,   // Module
	3:  SymbolKindPackage,   // Namespace
	4:  SymbolKindPackage,   // Package
	5:  SymbolKindClass,     // Class
	6:  SymbolKindMethod,    // Method
	7:  SymbolKindVar,       // Property
	8:  SymbolKindConst,     // Field
	9:  SymbolKindFunction,  // Constructor
	10: SymbolKindType,      // Enum
	11: SymbolKindInterface, // Interface
	12: SymbolKindFunction,  // Function
	13: SymbolKindVar,       // Variable
	14: SymbolKindConst,     // Constant
	15: SymbolKindConst,     // String
	16: SymbolKindConst,     // Number
	17: SymbolKindConst,     // Boolean
	18: SymbolKindConst,     // Array
	19: SymbolKindStruct,    // Object
	20: SymbolKindConst,     // Key
	21: SymbolKindConst,     // Null
	22: SymbolKindConst,     // EnumMember
	23: SymbolKindStruct,    // Struct
	24: SymbolKindType,      // Event
	25: SymbolKindFunction,  // Operator
	26: SymbolKindType,      // TypeParameter
}

func mapLSPKind(k int) SymbolKind {
	if sk, ok := lspKindMap[k]; ok {
		return sk
	}
	return SymbolKindUnknown
}

// WorkspaceSession represents an active connection to a language server process.
type WorkspaceSession struct {
	cmd     *exec.Cmd
	client  *JSONRPCClient
	rootURI string
}

// NewWorkspaceSession starts the language server for the given language and
// root directory, performs the LSP initialize handshake, and returns a ready
// session. Returns an error when the binary is missing or initialize fails.
func NewWorkspaceSession(ctx context.Context, language, root string) (*WorkspaceSession, error) {
	probe := DefaultRegistry.Probe(language)
	if probe.Status == ProbeStatusMissing {
		return nil, fmt.Errorf("lsp: no server available for %q (binary %q not found)", language, probe.Binary)
	}

	args := serverArgs(language, probe.Binary)
	cmd := exec.CommandContext(ctx, probe.Path, args...)

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("lsp: stdin pipe: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("lsp: stdout pipe: %w", err)
	}

	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("lsp: start %s: %w", probe.Binary, err)
	}

	client := NewJSONRPCClient(stdin, stdout)
	rootURI := "file://" + root

	params := initializeParams{
		ProcessID:    nil,
		RootURI:      rootURI,
		Capabilities: map[string]any{},
	}
	var result initializeResult
	if err := client.Call(ctx, "initialize", params, &result); err != nil {
		_ = client.Close()
		killAndReap(cmd)
		return nil, fmt.Errorf("lsp: initialize: %w", err)
	}
	if err := client.Notify("initialized", struct{}{}); err != nil {
		_ = client.Close()
		killAndReap(cmd)
		return nil, fmt.Errorf("lsp: initialized notification: %w", err)
	}

	return &WorkspaceSession{cmd: cmd, client: client, rootURI: rootURI}, nil
}

// WorkspaceSymbols queries the server for symbols matching query.
func (s *WorkspaceSession) WorkspaceSymbols(ctx context.Context, query string) (WorkspaceSymbolsResult, error) {
	var raw []lspSymbolInfo
	if err := s.client.Call(ctx, "workspace/symbol", symbolParams{Query: query}, &raw); err != nil {
		return WorkspaceSymbolsResult{}, fmt.Errorf("lsp: workspace/symbol: %w", err)
	}

	syms := make([]Symbol, 0, len(raw))
	for _, r := range raw {
		syms = append(syms, Symbol{
			Name: r.Name,
			Kind: mapLSPKind(r.Kind),
			File: uriToPath(r.Location.URI),
			Line: r.Location.Range.Start.Line + 1,
		})
	}
	return WorkspaceSymbolsResult{Query: query, Symbols: syms, Count: len(syms)}, nil
}

// DocumentSymbols queries the server for symbols in a specific file.
func (s *WorkspaceSession) DocumentSymbols(ctx context.Context, filePath string) (DocumentSymbolsResult, error) {
	params := documentSymbolParams{TextDocument: textDocumentIdentifier{URI: "file://" + filePath}}
	var raw json.RawMessage
	if err := s.client.Call(ctx, "textDocument/documentSymbol", params, &raw); err != nil {
		return DocumentSymbolsResult{}, fmt.Errorf("lsp: textDocument/documentSymbol: %w", err)
	}

	var docSyms []lspDocSymbol
	if err := json.Unmarshal(raw, &docSyms); err != nil {
		return DocumentSymbolsResult{}, nil // server returned SymbolInformation[] or empty — treat as empty
	}

	syms := make([]Symbol, 0, len(docSyms))
	for _, ds := range docSyms {
		syms = append(syms, Symbol{
			Name: ds.Name,
			Kind: mapLSPKind(ds.Kind),
			File: filePath,
			Line: ds.SelectionRange.Start.Line + 1,
		})
	}
	return DocumentSymbolsResult{File: filePath, Symbols: syms, Count: len(syms)}, nil
}

// FindReferences returns all reference locations for the symbol at line/col.
func (s *WorkspaceSession) FindReferences(ctx context.Context, filePath string, line, col int) (FindReferencesResult, error) {
	params := referencesParams{
		TextDocument: textDocumentIdentifier{URI: "file://" + filePath},
		Position:     position{Line: line - 1, Character: col},
		Context:      referenceContext{IncludeDeclaration: false},
	}
	var locs []lspLocation
	if err := s.client.Call(ctx, "textDocument/references", params, &locs); err != nil {
		return FindReferencesResult{}, fmt.Errorf("lsp: textDocument/references: %w", err)
	}

	refs := make([]Reference, 0, len(locs))
	for _, loc := range locs {
		refs = append(refs, Reference{
			File: uriToPath(loc.URI),
			Line: loc.Range.Start.Line + 1,
		})
	}
	return FindReferencesResult{References: refs, Count: len(refs)}, nil
}

// GotoDefinition returns the definition location for the symbol at line/col.
func (s *WorkspaceSession) GotoDefinition(ctx context.Context, filePath string, line, col int) (GotoDefinitionResult, error) {
	params := definitionParams{
		TextDocument: textDocumentIdentifier{URI: "file://" + filePath},
		Position:     position{Line: line - 1, Character: col},
	}
	var locs []lspLocation
	if err := s.client.Call(ctx, "textDocument/definition", params, &locs); err != nil {
		return GotoDefinitionResult{}, fmt.Errorf("lsp: textDocument/definition: %w", err)
	}

	if len(locs) == 0 {
		return GotoDefinitionResult{Found: false}, nil
	}
	loc := locs[0]
	return GotoDefinitionResult{
		Found: true,
		Definition: &Definition{
			File: uriToPath(loc.URI),
			Line: loc.Range.Start.Line + 1,
		},
	}, nil
}

// Shutdown sends LSP shutdown + exit, closes stdin, then waits for the process
// to exit with a 5-second deadline. Kills the process if the deadline is exceeded.
func (s *WorkspaceSession) Shutdown() error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	_ = s.client.Call(ctx, "shutdown", nil, nil)
	_ = s.client.Notify("exit", nil)
	_ = s.client.Close() // closes stdin → server exits → readLoop gets EOF and drains

	done := make(chan error, 1)
	go func() { done <- s.cmd.Wait() }()

	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		_ = s.cmd.Process.Kill()
		return <-done
	}
}

// killAndReap sends SIGKILL to cmd's process and reaps it in a background
// goroutine. cmd.Wait() must still be called even after Kill() — otherwise
// the process becomes a zombie under ukar-core (CD-LSP-SESSION-KILL-NO-WAIT,
// same bug class as CD-PTY-SESSION-MANAGER-WAIT). The returned channel
// closes once Wait() returns; production call sites ignore it (they've
// already returned an error and don't need the exit status) — it exists so
// tests can synchronize on the reap instead of racing cmd.ProcessState.
func killAndReap(cmd *exec.Cmd) <-chan struct{} {
	_ = cmd.Process.Kill()
	done := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(done)
	}()
	return done
}

// serverArgs returns any extra arguments required by specific servers.
func serverArgs(language, binary string) []string {
	switch binary {
	case "dart":
		return []string{"language-server", "--protocol=lsp"}
	case "typescript-language-server", "tsserver":
		return []string{"--stdio"}
	case "pyright-langserver":
		return []string{"--stdio"}
	case "kotlin-language-server":
		return []string{"--stdio"}
	case "bash-language-server":
		return []string{"--stdio"}
	case "yaml-language-server":
		return []string{"--stdio"}
	case "vscode-json-languageserver":
		return []string{"--stdio"}
	case "docker-langserver":
		return []string{"--stdio"}
	case "terraform-ls":
		return []string{"serve"}
	case "taplo":
		return []string{"lsp", "stdio"}
	}
	_ = language
	return nil
}

// uriToPath converts a file:// URI to an OS path, percent-decoding any
// encoded characters (e.g. spaces encoded as %20).
func uriToPath(uri string) string {
	if path, ok := strings.CutPrefix(uri, "file://"); ok {
		decoded, err := url.PathUnescape(path)
		if err != nil {
			return path
		}
		return decoded
	}
	return uri
}
