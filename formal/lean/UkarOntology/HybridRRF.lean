namespace UkarOntology

/-- Exact nonnegative rational with a strictly positive denominator. -/
structure Q where
  num : Nat
  den : Nat
  den_pos : 0 < den

namespace Q

def zero : Q := ⟨0, 1, by omega⟩

/-- Cross-multiplied rational ordering: a.num * b.den ≤ b.num * a.den. -/
def le (a b : Q) : Prop := a.num * b.den ≤ b.num * a.den

def add (a b : Q) : Q :=
  ⟨a.num * b.den + b.num * a.den, a.den * b.den, Nat.mul_pos a.den_pos b.den_pos⟩

def eqVal (a b : Q) : Prop := a.num * b.den = b.num * a.den

theorem le_refl (a : Q) : le a a := Nat.le_refl _

theorem eqVal_le {a b : Q} (h : eqVal a b) : le a b := Nat.le_of_eq h

theorem le_trans_eqVal_right {a b c : Q} (hab : le a b) (hbc : eqVal b c) : le a c := by
  unfold le eqVal at *
  have h1 : a.num * b.den * c.den ≤ b.num * a.den * c.den := Nat.mul_le_mul_right c.den hab
  have h2 : b.num * a.den * c.den = c.num * b.den * a.den := by
    calc
      b.num * a.den * c.den = (b.num * c.den) * a.den := by ac_rfl
      _ = (c.num * b.den) * a.den := by rw [hbc]
      _ = c.num * b.den * a.den := by ac_rfl
  rw [h2] at h1
  have h3 : (a.num * c.den) * b.den ≤ (c.num * a.den) * b.den := by
    simpa [Nat.mul_assoc, Nat.mul_left_comm, Nat.mul_comm] using h1
  exact Nat.le_of_mul_le_mul_right h3 b.den_pos

theorem add_comm_eqVal (a b : Q) : eqVal (add a b) (add b a) := by
  unfold eqVal add
  simp [Nat.add_comm, Nat.mul_comm]

theorem add_assoc_eqVal (a b c : Q) : eqVal (add (add a b) c) (add a (add b c)) := by
  unfold eqVal add
  simp [Nat.mul_add, Nat.mul_left_comm, Nat.mul_comm, Nat.add_assoc]

theorem add_le_add {a b c d : Q} (h1 : le a b) (h2 : le c d) : le (add a c) (add b d) := by
  unfold le add at *
  have hL : a.num * c.den * (b.den * d.den) ≤ b.num * a.den * c.den * d.den := by
    have t := Nat.mul_le_mul_right (c.den * d.den) h1
    simpa [Nat.mul_assoc, Nat.mul_left_comm, Nat.mul_comm] using t
  have hR : c.num * a.den * (b.den * d.den) ≤ d.num * b.den * a.den * c.den := by
    have t := Nat.mul_le_mul_right (a.den * b.den) h2
    simpa [Nat.mul_assoc, Nat.mul_left_comm, Nat.mul_comm] using t
  have hsum := Nat.add_le_add hL hR
  calc
    (a.num * c.den + c.num * a.den) * (b.den * d.den)
        = a.num * c.den * (b.den * d.den) + c.num * a.den * (b.den * d.den) := by
          simp [Nat.add_mul]
    _ ≤ b.num * a.den * c.den * d.den + d.num * b.den * a.den * c.den := hsum
    _ = (b.num * d.den + d.num * b.den) * (a.den * c.den) := by
          simp [Nat.mul_add, Nat.mul_left_comm, Nat.mul_comm]

end Q

/-- One Reciprocal Rank Fusion term: 0 when absent (r = 0), else 1 / (k + r). -/
def rrfTerm (k r : Nat) (hk : 0 < k) : Q :=
  if r = 0 then Q.zero else ⟨1, k + r, by omega⟩

/-- Three-channel RRF score fusing vector, full-text, and trigram ranks. -/
def rrfScore3 (k r1 r2 r3 : Nat) (hk : 0 < k) : Q :=
  Q.add (Q.add (rrfTerm k r1 hk) (rrfTerm k r2 hk)) (rrfTerm k r3 hk)

/-- Higher (smaller) positive rank always yields a greater-or-equal RRF term. -/
theorem rrfTerm_antitone (k r1 r2 : Nat) (hk : 0 < k) (hpos : 0 < r1) (hle : r1 ≤ r2) :
    Q.le (rrfTerm k r2 hk) (rrfTerm k r1 hk) := by
  have hr1 : r1 ≠ 0 := by omega
  have hr2 : r2 ≠ 0 := by omega
  simp [rrfTerm, hr1, hr2, Q.le]
  omega

/-- Every single RRF term is bounded above by 1 / (k + 1). -/
theorem rrfTerm_upper_bound (k r : Nat) (hk : 0 < k) :
    Q.le (rrfTerm k r hk) ⟨1, k + 1, by omega⟩ := by
  by_cases hr : r = 0
  · simp [rrfTerm, hr, Q.zero, Q.le]
  · simp [rrfTerm, hr, Q.le]
    omega

/-- The three-channel RRF score is bounded above by 3 / (k + 1). -/
theorem rrfScore3_upper_bound (k r1 r2 r3 : Nat) (hk : 0 < k) :
    Q.le (rrfScore3 k r1 r2 r3 hk) ⟨3, k + 1, by omega⟩ := by
  let u : Q := ⟨1, k + 1, by omega⟩
  have h1 : Q.le (rrfTerm k r1 hk) u := rrfTerm_upper_bound k r1 hk
  have h2 : Q.le (rrfTerm k r2 hk) u := rrfTerm_upper_bound k r2 hk
  have h3 : Q.le (rrfTerm k r3 hk) u := rrfTerm_upper_bound k r3 hk
  have hsum : Q.le (rrfScore3 k r1 r2 r3 hk) (Q.add (Q.add u u) u) :=
    Q.add_le_add (Q.add_le_add h1 h2) h3
  have heq : Q.eqVal (Q.add (Q.add u u) u) ⟨3, k + 1, by omega⟩ := by
    unfold Q.eqVal Q.add
    show ((1 * (k + 1) + 1 * (k + 1)) * (k + 1) + 1 * ((k + 1) * (k + 1))) * (k + 1) =
      3 * (((k + 1) * (k + 1)) * (k + 1))
    simp [Nat.add_mul, Nat.mul_add, Nat.mul_assoc]
    omega
  exact Q.le_trans_eqVal_right hsum heq

/-- Swapping channels 1 and 2 preserves the exact rational RRF score. -/
theorem rrfScore3_comm_12 (k r1 r2 r3 : Nat) (hk : 0 < k) :
    Q.eqVal (rrfScore3 k r1 r2 r3 hk) (rrfScore3 k r2 r1 r3 hk) := by
  unfold rrfScore3 Q.eqVal Q.add
  simp [Nat.mul_add, Nat.mul_left_comm, Nat.mul_comm, Nat.add_comm]

/-- Swapping channels 2 and 3 preserves the exact rational RRF score. -/
theorem rrfScore3_comm_23 (k r1 r2 r3 : Nat) (hk : 0 < k) :
    Q.eqVal (rrfScore3 k r1 r2 r3 hk) (rrfScore3 k r1 r3 r2 hk) := by
  unfold rrfScore3 Q.eqVal Q.add
  simp [Nat.mul_add, Nat.mul_left_comm, Nat.mul_comm, Nat.add_comm, Nat.add_left_comm]

/-- Minimal embedding record modeled for tenant-isolation proofs. -/
structure SearchDoc where
  id : Nat
  ws : Nat

/-- SQL-first tenant filter followed by any subset/permutation ranker and LIMIT k. -/
def hybridSearch (ws k : Nat) (docs : List SearchDoc) (rank : List SearchDoc → List SearchDoc) : List SearchDoc :=
  (rank (docs.filter (fun d => d.ws == ws))).take k

/-- Every document returned by hybridSearch strictly belongs to the queried workspace. -/
theorem tenant_filter_sound
    (ws k : Nat)
    (docs : List SearchDoc)
    (rank : List SearchDoc → List SearchDoc)
    (hrank : ∀ xs d, d ∈ rank xs → d ∈ xs)
    (d : SearchDoc)
    (hmem : d ∈ hybridSearch ws k docs rank) :
    d.ws = ws := by
  unfold hybridSearch at hmem
  have h1 : d ∈ rank (docs.filter (fun x => x.ws == ws)) := List.mem_of_mem_take hmem
  have h2 : d ∈ docs.filter (fun x => x.ws == ws) := hrank _ _ h1
  have h3 := (List.mem_filter.mp h2).2
  exact beq_iff_eq.mp h3

end UkarOntology
