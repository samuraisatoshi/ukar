package lsp

// SymbolKind classifies a code symbol.
type SymbolKind string

const (
	SymbolKindFunction  SymbolKind = "function"
	SymbolKindMethod    SymbolKind = "method"
	SymbolKindClass     SymbolKind = "class"
	SymbolKindInterface SymbolKind = "interface"
	SymbolKindStruct    SymbolKind = "struct"
	SymbolKindConst     SymbolKind = "const"
	SymbolKindVar       SymbolKind = "var"
	SymbolKindType      SymbolKind = "type"
	SymbolKindPackage   SymbolKind = "package"
	SymbolKindUnknown   SymbolKind = "unknown"
)

// Symbol represents a code symbol (function, type, variable, etc.) in a file.
type Symbol struct {
	Name string     `json:"name"`
	Kind SymbolKind `json:"kind"`
	File string     `json:"file"`
	Line int        `json:"line"`
}

// Reference is a location where a symbol is used.
type Reference struct {
	File    string `json:"file"`
	Line    int    `json:"line"`
	Context string `json:"context"`
}

// Definition is the location where a symbol is defined.
type Definition struct {
	File    string `json:"file"`
	Line    int    `json:"line"`
	Preview string `json:"preview"`
}

// DocumentSymbolsResult is returned by DocumentSymbols.
type DocumentSymbolsResult struct {
	File    string   `json:"file"`
	Symbols []Symbol `json:"symbols"`
	Count   int      `json:"count"`
}

// FindReferencesResult is returned by FindReferences.
type FindReferencesResult struct {
	Symbol     string      `json:"symbol"`
	References []Reference `json:"references"`
	Count      int         `json:"count"`
}

// GotoDefinitionResult is returned by GotoDefinition.
type GotoDefinitionResult struct {
	Symbol     string      `json:"symbol"`
	Definition *Definition `json:"definition,omitempty"`
	Found      bool        `json:"found"`
}

// WorkspaceSymbolsResult is returned by WorkspaceSymbols.
type WorkspaceSymbolsResult struct {
	Query   string   `json:"query"`
	Symbols []Symbol `json:"symbols"`
	Count   int      `json:"count"`
}
