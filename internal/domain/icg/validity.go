package icg

// EntityValidityPolicyID names the built-in check that keeps a contradictory or self-declared
// invalid entity from counting as compliant (obsidian-vault/12-Scope-Docs/CD-ICG-MCP-CORRECTION-SURFACE.md).
const EntityValidityPolicyID = "entity-validity"

// MetadataInvalidKey is the metadata key an owner sets to true to declare an
// entity invalid; free text such as a note is never read as a declaration.
const MetadataInvalidKey = "invalid"
