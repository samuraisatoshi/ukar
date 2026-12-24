namespace UkarOntology

/-- Lifecycle state of a rule or edge modeled for drift, gates, and quarantine. -/
inductive RuleState where
  | planned
  | proposed
  | implemented
  | verified
  | drifted
  | deprecated
  deriving DecidableEq, Repr

/-- Deterministic hash-drift check matching internal/domain/ontology/drift_detector.go. -/
def detectDrift (st : RuleState) (oldHash newHash : Nat) : RuleState :=
  match st with
  | .implemented => if oldHash = newHash then .implemented else .drifted
  | .verified    => if oldHash = newHash then .verified else .drifted
  | other        => other

/-- Hash mismatch on an implemented or verified edge transitions strictly to drifted. -/
theorem detectDrift_marks_stale (st : RuleState) (h1 h2 : Nat)
    (hactive : st = .implemented ∨ st = .verified) (hne : h1 ≠ h2) :
    detectDrift st h1 h2 = .drifted := by
  cases hactive with
  | inl hi => simp [hi, detectDrift, hne]
  | inr hv => simp [hv, detectDrift, hne]

/-- Matching hash preserves edge status unchanged. -/
theorem detectDrift_preserves_fresh (st : RuleState) (h : Nat) :
    detectDrift st h h = st := by
  cases st <;> simp [detectDrift]

/-- Card completeness rule record. -/
structure CardRule where
  critical : Bool
  state    : RuleState
  deriving DecidableEq, Repr

/-- Gate predicate: every critical rule must be verified (not planned, drifted, or proposed). -/
def cardGateAllows : List CardRule → Bool
  | [] => true
  | r :: rs =>
    let ok := !r.critical || r.state == .verified
    ok && cardGateAllows rs

/-- Soundness of the ontology completeness gate. -/
theorem cardGateAllows_sound (rules : List CardRule) (h : cardGateAllows rules = true) :
    ∀ r ∈ rules, r.critical = true →
      r.state = .verified ∧ r.state ≠ .drifted ∧ r.state ≠ .proposed := by
  induction rules with
  | nil =>
    intro r hr
    cases hr
  | cons x xs ih =>
    intro r hr hc
    simp [cardGateAllows, Bool.and_eq_true] at h
    rcases List.mem_cons.mp hr with rfl | hmem
    · rcases h.1 with hf | hv
      · simp [hc] at hf
      · simp [hv]
    · exact ih h.2 r hmem hc

/-- Quarantine proposal record produced by optional LLM mining. -/
structure Proposal where
  hasEvidence : Bool
  state       : RuleState
  deriving DecidableEq, Repr

/-- LLM proposals enter strictly in proposed state; proposals without evidence are rejected. -/
def proposeLLM (hasEvidence : Bool) : Option Proposal :=
  if hasEvidence then some ⟨true, .proposed⟩ else none

/-- Promotion transitions a proposed item with evidence to implemented (never auto-verified). -/
def promoteProposal (p : Proposal) : Option RuleState :=
  if p.hasEvidence && p.state == .proposed then some .implemented else none

/-- Every accepted LLM proposal starts in proposed state with evidence. -/
theorem quarantine_never_auto_verified (hasEv : Bool) (p : Proposal)
    (hp : proposeLLM hasEv = some p) :
    p.hasEvidence = true ∧ p.state = .proposed ∧ p.state ≠ .verified := by
  unfold proposeLLM at hp
  by_cases h : hasEv = true
  · simp [h] at hp
    cases hp
    decide
  · simp [h] at hp

/-- Promoting a proposal without evidence is always refused. -/
theorem promote_requires_evidence (p : Proposal) (hno : p.hasEvidence = false) :
    promoteProposal p = none := by
  simp [promoteProposal, hno]

end UkarOntology
