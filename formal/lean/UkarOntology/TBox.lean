namespace UkarOntology

/-- All 19 ontology classes defined in `internal/ontology/domain-tbox.yaml`. -/
inductive ClassId where
  | entity
  | intent
  | objective
  | problem
  | semantic
  | capability
  | business_rule
  | invariant
  | governance
  | decision
  | constraint
  | artifact
  | code_entity
  | icg_entity
  | kanban_epic
  | kanban_card
  | cardtask
  | vault_doc
  | tla_spec
  deriving DecidableEq, Repr

/-- Direct parent relation mirroring `domain-tbox.yaml`. -/
def parent : ClassId → Option ClassId
  | .entity        => none
  | .intent        => some .entity
  | .semantic      => some .entity
  | .governance    => some .entity
  | .artifact      => some .entity
  | .objective     => some .intent
  | .problem       => some .intent
  | .capability    => some .semantic
  | .business_rule => some .semantic
  | .invariant     => some .semantic
  | .decision      => some .governance
  | .constraint    => some .governance
  | .code_entity   => some .artifact
  | .icg_entity    => some .artifact
  | .kanban_epic   => some .artifact
  | .kanban_card   => some .artifact
  | .cardtask      => some .artifact
  | .vault_doc     => some .artifact
  | .tla_spec      => some .artifact

/-- Abstract classes cannot be instantiated directly as endpoints. -/
def isAbstract : ClassId → Bool
  | .entity     => true
  | .intent     => true
  | .semantic   => true
  | .governance => true
  | .artifact   => true
  | _           => false

/-- Hierarchy depth from the root `entity`. -/
def depth : ClassId → Nat
  | .entity     => 0
  | .intent     => 1
  | .semantic   => 1
  | .governance => 1
  | .artifact   => 1
  | _           => 2

/-- All 17 directed relation kinds defined in `internal/ontology/domain-tbox.yaml`. -/
inductive RelationKind where
  | motivated_by
  | decomposes_into
  | protects
  | mitigates
  | conflicts_with
  | constrains
  | supersedes
  | resolves
  | realized_by
  | enforced_by
  | verified_by
  | governed_by
  | addresses
  | deployed_on
  | reads_datastore
  | reads_secret
  | exposes_endpoint
  deriving DecidableEq, Repr

def inDomain : RelationKind → ClassId → Bool
  | .motivated_by, c     => c == .objective || c == .capability || c == .decision
  | .decomposes_into, c  => c == .objective || c == .capability || c == .problem || c == .business_rule
  | .protects, c         => c == .business_rule || c == .invariant || c == .constraint || c == .decision
  | .mitigates, c        => c == .business_rule || c == .invariant || c == .constraint || c == .decision || c == .capability
  | .conflicts_with, c   => c == .business_rule || c == .invariant || c == .constraint || c == .decision || c == .objective
  | .constrains, c       => c == .constraint || c == .invariant || c == .decision
  | .supersedes, c       => c == .decision || c == .business_rule || c == .constraint
  | .resolves, c         => c == .decision || c == .business_rule || c == .kanban_epic || c == .kanban_card || c == .cardtask
  | .realized_by, c      => c == .capability || c == .objective
  | .enforced_by, c      => c == .business_rule || c == .invariant || c == .constraint
  | .verified_by, c      => c == .business_rule || c == .invariant || c == .objective || c == .constraint || c == .decision
  | .governed_by, c      => c == .code_entity || c == .icg_entity || c == .capability || c == .kanban_card || c == .cardtask
  | .addresses, c        => c == .kanban_epic || c == .kanban_card || c == .cardtask || c == .decision
  | .deployed_on, c      => c == .code_entity || c == .capability
  | .reads_datastore, c  => c == .code_entity || c == .capability
  | .reads_secret, c     => c == .code_entity || c == .capability
  | .exposes_endpoint, c => c == .code_entity || c == .capability

def inRange : RelationKind → ClassId → Bool
  | .motivated_by, c     => c == .problem || c == .objective
  | .decomposes_into, c  => c == .objective || c == .capability || c == .problem || c == .business_rule || c == .invariant
  | .protects, c         => c == .objective || c == .capability
  | .mitigates, c        => c == .problem
  | .conflicts_with, c   => c == .business_rule || c == .invariant || c == .constraint || c == .decision || c == .objective
  | .constrains, c       => c == .capability || c == .business_rule || c == .objective || c == .code_entity || c == .icg_entity
  | .supersedes, c       => c == .decision || c == .business_rule || c == .constraint
  | .resolves, c         => c == .problem || c == .constraint
  | .realized_by, c      => c == .code_entity || c == .cardtask || c == .icg_entity || c == .capability
  | .enforced_by, c      => c == .code_entity || c == .cardtask || c == .icg_entity
  | .verified_by, c      => c == .code_entity || c == .tla_spec || c == .cardtask || c == .vault_doc
  | .governed_by, c      => c == .business_rule || c == .invariant || c == .constraint || c == .decision
  | .addresses, c        => c == .problem || c == .objective || c == .capability || c == .business_rule
  | .deployed_on, c      => c == .icg_entity
  | .reads_datastore, c  => c == .icg_entity
  | .reads_secret, c     => c == .icg_entity
  | .exposes_endpoint, c => c == .icg_entity

/-- Mirror of `TBox.ValidateEdge`: rejects abstract endpoints and enforces domain/range. -/
def validateEdge (fromCls toCls : ClassId) (rel : RelationKind) : Bool :=
  !isAbstract fromCls && !isAbstract toCls && inDomain rel fromCls && inRange rel toCls

/-- The class hierarchy is strictly decreasing in depth toward `entity`, hence acyclic. -/
theorem parent_depth_lt : ∀ (c p : ClassId), parent c = some p → depth p < depth c := by
  intro c p h
  cases c <;> cases p <;> simp [parent, depth] at h ⊢

/-- Every class reaches root `entity` in at most two parent hops. -/
theorem concrete_reaches_entity : ∀ (c : ClassId),
    c = .entity ∨ parent c = some .entity ∨ (∃ p, parent c = some p ∧ parent p = some .entity) := by
  intro c
  cases c <;> simp [parent]

/-- No valid ontology edge can ever have an abstract endpoint. -/
theorem validateEdge_rejects_abstract : ∀ (f t : ClassId) (r : RelationKind),
    validateEdge f t r = true → isAbstract f = false ∧ isAbstract t = false := by
  intro f t r h
  simp only [validateEdge, Bool.and_eq_true, Bool.not_eq_true'] at h
  exact ⟨h.1.1.1, h.1.1.2⟩

/-- `enforced_by` only connects semantic/governance constraints to executable/infra targets. -/
theorem validateEdge_enforced_by_sound : ∀ (f t : ClassId),
    validateEdge f t .enforced_by = true →
      (f = .business_rule ∨ f = .invariant ∨ f = .constraint) ∧
      (t = .code_entity ∨ t = .cardtask ∨ t = .icg_entity) := by
  intro f t h
  cases f <;> cases t <;> simp [validateEdge, isAbstract, inDomain, inRange] at h ⊢

/-- All four ICG-bridge relations connect only `code_entity`/`capability` to `icg_entity`. -/
theorem validateEdge_icg_targets : ∀ (f t : ClassId) (r : RelationKind),
    (r = .deployed_on ∨ r = .reads_datastore ∨ r = .reads_secret ∨ r = .exposes_endpoint) →
    validateEdge f t r = true →
      t = .icg_entity ∧ (f = .code_entity ∨ f = .capability) := by
  intro f t r hr h
  rcases hr with rfl | rfl | rfl | rfl <;>
    (cases f <;> cases t <;> simp [validateEdge, isAbstract, inDomain, inRange] at h ⊢)

/-- Negative soundness check: inverted `enforced_by` edges are always rejected. -/
theorem validateEdge_rejects_inverted_enforced_by :
    validateEdge .code_entity .business_rule .enforced_by = false := by
  decide

end UkarOntology
