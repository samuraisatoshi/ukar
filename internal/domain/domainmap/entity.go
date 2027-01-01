package domainmap

// EntityKind classifies the syntactic role of a code symbol discovered during
// extraction. The values correspond to Go (and, by convention, other language)
// top-level declaration categories.
type EntityKind string

const (
	// EntityKindFunc represents a top-level function declaration.
	EntityKindFunc EntityKind = "func"

	// EntityKindMethod represents a method declaration on a named type.
	EntityKindMethod EntityKind = "method"

	// EntityKindType represents a generic named-type declaration (catch-all for
	// aliases, type definitions that are not struct or interface).
	EntityKindType EntityKind = "type"

	// EntityKindInterface represents a named interface type declaration.
	EntityKindInterface EntityKind = "interface"

	// EntityKindStruct represents a named struct type declaration.
	EntityKindStruct EntityKind = "struct"

	// EntityKindVar represents a package-level variable declaration.
	EntityKindVar EntityKind = "var"

	// EntityKindConst represents a package-level constant declaration.
	EntityKindConst EntityKind = "const"

	// EntityKindPackage represents the package node itself (one per package
	// path); used as an anchor for import-level relations.
	EntityKindPackage EntityKind = "package"
)

// CodeEntity is the aggregate root of the domainmap bounded context. It models
// a single named symbol (function, type, interface, …) discovered in source
// code and uniquely identifies it within a workspace by its fully-qualified
// name (FQN).
//
// FQN format is extractor-defined (e.g. "github.com/foo/bar.MyType.Method" for
// Go) and is treated as an opaque string at the domain level.
type CodeEntity struct {
	// FQN is the fully-qualified name, unique per (FQN, WorkspaceID) pair.
	// It is the primary key used in relations and queries.
	FQN string `json:"fqn"`

	// Kind classifies what syntactic role this symbol plays.
	Kind EntityKind `json:"kind"`

	// Name is the short (unqualified) symbol name, e.g. "MyType".
	Name string `json:"name"`

	// Package is the import path of the package that declares this symbol.
	Package string `json:"package"`

	// File is the relative or absolute path of the source file.
	File string `json:"file"`

	// Line is the 1-based line number of the declaration (start of the span).
	Line int `json:"line"`

	// EndLine is the 1-based, inclusive line number where the declaration's
	// body ends (CD-DOMAINMAP-ENDLINE). 0 means unknown — either the entity
	// predates this field, or its extractor has no reliable notion of "end of
	// block" (regex-based fallback extractors, Rust, Dart).
	EndLine int `json:"end_line,omitempty"`

	// WorkspaceID scopes this entity to a specific analysis workspace.
	WorkspaceID string `json:"workspace_id"`

	// EmbeddingID is an optional foreign key into the embeddings table.
	// An empty string indicates no embedding has been computed yet.
	EmbeddingID string `json:"embedding_id,omitempty"`

	// ContentHash fingerprints the pure code symbol content written by
	// extraction/analyze and checked by ontology_edges-verify (EP-118 W3).
	// Persistence preserves an existing EmbeddingID and EmbedHash across a
	// re-analyze when ContentHash is unchanged.
	ContentHash string `json:"content_hash,omitempty"`

	// EmbedHash fingerprints the rich RAG document (RichEntityDoc.ContentHash)
	// written only by EmbeddingWorker. Keeping it separate from ContentHash
	// prevents ontology/context updates from triggering false edge drift.
	EmbedHash string `json:"embed_hash,omitempty"`

	// Metadata carries arbitrary key-value annotations (e.g. "visibility",
	// "deprecated", "module"). The domain never interprets these values.
	Metadata map[string]string `json:"metadata,omitempty"`
}

// NewCodeEntity constructs a validated CodeEntity.
//
// Validation rules:
//   - fqn must be non-empty; ErrEmptyFQN is returned otherwise.
//   - metadata is copied defensively — mutations to the input map after
//     construction do not affect the returned entity.
func NewCodeEntity(
	fqn string,
	kind EntityKind,
	name, pkg, file string,
	line int,
	workspaceID, embeddingID string,
	metadata map[string]string,
) (CodeEntity, error) {
	if fqn == "" {
		return CodeEntity{}, ErrEmptyFQN
	}

	// Defensive copy: prevent aliasing of the caller's map.
	m := make(map[string]string, len(metadata))
	for k, v := range metadata {
		m[k] = v
	}

	return CodeEntity{
		FQN:         fqn,
		Kind:        kind,
		Name:        name,
		Package:     pkg,
		File:        file,
		Line:        line,
		WorkspaceID: workspaceID,
		EmbeddingID: embeddingID,
		Metadata:    m,
	}, nil
}
