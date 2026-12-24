// Package ontology holds the versioned ontology files of the security surface gate (EP-SECURITY-SURFACE-GATE).
package ontology

import _ "embed"

// TBoxYAML is internal/ontology/tbox.yaml, the ICG class hierarchy (CD-ICG-SUBSUMPTION).
// The file is under internal/ so that each build path, the container image included, embeds it.
//
//go:embed tbox.yaml
var TBoxYAML []byte

// TechVocabYAML is internal/ontology/tech-vocab.yaml, the canonical technology ids (CD-WORKSPACE-STACK-VOCAB).
//
//go:embed tech-vocab.yaml
var TechVocabYAML []byte

// SourceTypesYAML is internal/ontology/source-types.yaml, the map from model resource kinds to ICG types (CD-ICG-ENTITY-IDENTITY).
//
//go:embed source-types.yaml
var SourceTypesYAML []byte

// SecRolesYAML is internal/ontology/sec-roles.yaml, the security role rules of the code graph (CD-DOMAINMAP-SECURITY-ROLES).
//
//go:embed sec-roles.yaml
var SecRolesYAML []byte

// SecSurfaceRulesYAML, SecSurfaceFactsYAML and SecSurfaceRefsYAML are the security ontology (CD-SECSURF-ONTOLOGY).
// SecSurfaceRefsPin is the SHA-256 of the reference file. The loader refuses the file when the hash differs.
//
//go:embed secsurface-rules.yaml
var SecSurfaceRulesYAML []byte

//go:embed secsurface-facts.yaml
var SecSurfaceFactsYAML []byte

//go:embed secsurface-refs.yaml
var SecSurfaceRefsYAML []byte

//go:embed secsurface-refs.sha256
var SecSurfaceRefsPin string

// SecSurfaceMarkersYAML is the marker vocabulary of the stack resolver (CD-SECSURF-STACK-RESOLVER).
//
//go:embed secsurface-markers.yaml
var SecSurfaceMarkersYAML []byte

// DomainTBoxYAML is internal/ontology/domain-tbox.yaml, the unified domain ontology TBox (CD-ONTO-01).
//
//go:embed domain-tbox.yaml
var DomainTBoxYAML []byte
