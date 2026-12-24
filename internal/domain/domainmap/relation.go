package domainmap

// RelationKind classifies the semantic nature of a directed edge between two
// code entities.
type RelationKind string

const (
	// RelationKindImplements indicates that the source entity implements the
	// target interface (structural or explicit implementation).
	RelationKindImplements RelationKind = "implements"

	// RelationKindEmbeds indicates that the source struct or interface embeds
	// the target type or interface.
	RelationKindEmbeds RelationKind = "embeds"

	// RelationKindCalls indicates a call-graph edge: the source function or
	// method calls the target function or method.
	RelationKindCalls RelationKind = "calls"

	// RelationKindImports indicates that the source package imports the target
	// package.
	RelationKindImports RelationKind = "imports"

	// RelationKindDepends indicates a broader dependency (e.g. module-level or
	// configuration-level), coarser than a call or import edge.
	RelationKindDepends RelationKind = "depends"

	// RelationKindReferences indicates that the source entity references the
	// target entity (e.g. type usage without embedding or implementing).
	RelationKindReferences RelationKind = "references"

	// RelationKindExtends indicates that the source class or type explicitly
	// extends (inherits from) the target class. Distinct from RelationKindEmbeds
	// (anonymous composition) and RelationKindImplements (interface satisfaction).
	RelationKindExtends RelationKind = "extends"
)

// ---------------------------------------------------------------------------
// Confidence tier constants
// ---------------------------------------------------------------------------

// ConfidenceExtracted is the confidence score for edges extracted
// deterministically from the AST (syntactically verified). Value: 1.0.
const ConfidenceExtracted float32 = 1.0

// ConfidenceInferred is the confidence score for edges derived by heuristic
// reasoning (e.g. call-graph cross-file resolution). Value: 0.8.
const ConfidenceInferred float32 = 0.8

// ConfidenceAmbiguous is the confidence score for edges that are uncertain
// and should be reviewed. Value: 0.5.
const ConfidenceAmbiguous float32 = 0.5

// ---------------------------------------------------------------------------
// Verification provenance metadata
// ---------------------------------------------------------------------------

// MetadataKeyVerifiedBy is the Relation.Metadata key that marks an edge as
// verified by a specific analysis pass, distinct from Confidence (which
// measures parse certainty, NOT semantic verification — ConfidenceExtracted
// =1.0 means "the AST syntactically contains this", e.g. a class's textual
// "implements X" clause, which several tree-sitter/regex extractors emit for
// RelationKindImplements WITHOUT any type-checker ever confirming the class
// actually satisfies the interface). Absent means "not specially verified".
const MetadataKeyVerifiedBy = "verified_by"

// VerifiedByTypeCheck is the MetadataKeyVerifiedBy value set ONLY by a real
// type-checker pass (e.g. internal/infra/extractor/typecheck_pass.go's Go
// types.Implements() check) — the signal query_service.Implementors trusts
// (CD-DOMAINMAP-SCOPE-OVERLAP-RESIDUALS round-2 review Critical: Confidence
// alone was not a safe proxy for this, since tree-sitter's implements
// detection is purely syntactic and also emits ConfidenceExtracted=1.0).
const VerifiedByTypeCheck = "typecheck"

// validRelationKinds is a compile-time-maintained set used to validate
// caller-supplied RelationKind values quickly.
var validRelationKinds = map[RelationKind]struct{}{
	RelationKindImplements: {},
	RelationKindEmbeds:     {},
	RelationKindCalls:      {},
	RelationKindImports:    {},
	RelationKindDepends:    {},
	RelationKindReferences: {},
	RelationKindExtends:    {},
}

// Relation is a directed, weighted edge in the code graph. It links two
// CodeEntity nodes identified by their FQNs and carries a confidence score
// that reflects how certain the extractor is about this relationship.
type Relation struct {
	// From is the FQN of the source entity (the edge origin).
	From string

	// To is the FQN of the target entity (the edge destination).
	To string

	// Kind classifies the semantic nature of this edge.
	Kind RelationKind

	// Confidence is the extractor's certainty in [0, 1]. Higher values
	// indicate higher certainty (e.g. 1.0 for a syntactically verified call).
	Confidence float32

	// WorkspaceID scopes this relation to a specific analysis workspace.
	// It mirrors the CodeEntity.WorkspaceID convention and is required by
	// persistence adapters. The domain constructors do not populate it — set
	// it explicitly before passing to RelationWriter.Save.
	WorkspaceID string

	// Metadata carries arbitrary key-value annotations for this edge.
	Metadata map[string]string
}

// NewRelation constructs a validated Relation.
//
// Validation rules:
//   - kind must be one of the declared RelationKind constants; ErrInvalidRelationKind
//     is returned otherwise.
//   - confidence is clamped to [0, 1]: values below 0 become 0, values above 1
//     become 1.
//   - metadata is copied defensively.
func NewRelation(
	from, to string,
	kind RelationKind,
	confidence float32,
	metadata map[string]string,
) (Relation, error) {
	if _, ok := validRelationKinds[kind]; !ok {
		return Relation{}, ErrInvalidRelationKind
	}

	// Clamp confidence to [0, 1].
	if confidence < 0 {
		confidence = 0
	} else if confidence > 1 {
		confidence = 1
	}

	// Defensive copy.
	m := make(map[string]string, len(metadata))
	for k, v := range metadata {
		m[k] = v
	}

	return Relation{
		From:       from,
		To:         to,
		Kind:       kind,
		Confidence: confidence,
		Metadata:   m,
	}, nil
}
