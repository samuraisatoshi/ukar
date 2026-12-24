import UkarOntology.HybridRRF

namespace UkarOntology

/-- Evidence provenance trust tiers matching internal/domain/rag/evidence_subgraph.go. -/
inductive ProvTier where
  | drifted
  | inferred
  | extracted
  | authored
  | verified
  deriving DecidableEq, Repr

/-- Scaled integer multiplier (x100): 50, 85, 100, 110, 125. -/
def provMult : ProvTier → Nat
  | .drifted   => 50
  | .inferred  => 85
  | .extracted => 100
  | .authored  => 110
  | .verified  => 125

/-- Scaled provenance-weighted score at equal similarity and freshness. -/
def finalScore (sim : Nat) (t : ProvTier) (fresh : Nat) : Nat :=
  sim * provMult t * fresh

/-- Verified evidence strictly outranks inferred evidence at equal similarity and freshness. -/
theorem verified_strictly_beats_inferred (sim fresh : Nat) (hs : 0 < sim) (hf : 0 < fresh) :
    finalScore sim .inferred fresh < finalScore sim .verified fresh := by
  unfold finalScore provMult
  have h1 : sim * 85 < sim * 125 := Nat.mul_lt_mul_of_pos_left (by omega) hs
  exact Nat.mul_lt_mul_of_pos_right h1 hf

/-- Full strict trust chain: drifted < inferred < extracted < authored < verified. -/
theorem provenance_strict_chain (sim fresh : Nat) (hs : 0 < sim) (hf : 0 < fresh) :
    finalScore sim .drifted fresh < finalScore sim .inferred fresh ∧
    finalScore sim .inferred fresh < finalScore sim .extracted fresh ∧
    finalScore sim .extracted fresh < finalScore sim .authored fresh ∧
    finalScore sim .authored fresh < finalScore sim .verified fresh := by
  unfold finalScore provMult
  refine ⟨?_, ?_, ?_, ?_⟩
  · exact Nat.mul_lt_mul_of_pos_right (Nat.mul_lt_mul_of_pos_left (by simp) hs) hf
  · exact Nat.mul_lt_mul_of_pos_right (Nat.mul_lt_mul_of_pos_left (by simp) hs) hf
  · exact Nat.mul_lt_mul_of_pos_right (Nat.mul_lt_mul_of_pos_left (by simp) hs) hf
  · exact Nat.mul_lt_mul_of_pos_right (Nat.mul_lt_mul_of_pos_left (by simp) hs) hf

/-- Drifted evidence is strictly penalized below every non-drifted provenance tier. -/
theorem drifted_strictly_penalized (sim fresh : Nat) (t : ProvTier)
    (hs : 0 < sim) (hf : 0 < fresh) (ht : t ≠ .drifted) :
    finalScore sim .drifted fresh < finalScore sim t fresh := by
  cases t with
  | drifted => exact absurd rfl ht
  | inferred => exact (provenance_strict_chain sim fresh hs hf).1
  | extracted =>
    exact Nat.lt_trans (provenance_strict_chain sim fresh hs hf).1 (provenance_strict_chain sim fresh hs hf).2.1
  | authored =>
    have hc := provenance_strict_chain sim fresh hs hf
    exact Nat.lt_trans hc.1 (Nat.lt_trans hc.2.1 hc.2.2.1)
  | verified =>
    have hc := provenance_strict_chain sim fresh hs hf
    exact Nat.lt_trans hc.1 (Nat.lt_trans hc.2.1 (Nat.lt_trans hc.2.2.1 hc.2.2.2))

/-- Hyperbolic freshness multiplier 1 / (1 + age / 90) = 90 / (90 + age). -/
def freshQ (age : Nat) : Q := ⟨90, 90 + age, by omega⟩

/-- Older evidence never receives a higher freshness multiplier. -/
theorem staleness_antitone (a1 a2 : Nat) (hle : a1 ≤ a2) :
    Q.le (freshQ a2) (freshQ a1) := by
  unfold Q.le freshQ
  simp
  omega

/-- Greedy token-budget packer over a list of node token counts. -/
def packLoop (rem : Nat) : List Nat → List Nat
  | [] => []
  | x :: xs =>
    if x ≤ rem then x :: packLoop (rem - x) xs
    else packLoop rem xs

/-- The packed node token sum never exceeds the caller's token budget. -/
theorem packLoop_within_budget (rem : Nat) (xs : List Nat) :
    (packLoop rem xs).sum ≤ rem := by
  induction xs generalizing rem with
  | nil => simp [packLoop]
  | cons x xs ih =>
    unfold packLoop
    by_cases h : x ≤ rem
    · simp [h]
      have hsub := ih (rem - x)
      omega
    · simp [h]
      exact ih rem

end UkarOntology
