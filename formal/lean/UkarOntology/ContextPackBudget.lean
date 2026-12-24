namespace UkarOntology

/-- A single candidate item eligible for inclusion in a ContextPack. -/
structure PackItem where
  id     : Nat
  tokens : Nat
  refId  : Nat
  deriving DecidableEq, Repr

/-- Total token cost of a list of PackItems. -/
def totalTokens : List PackItem → Nat
  | []      => 0
  | x :: xs => x.tokens + totalTokens xs

/-- Greedy budgeted packer matching internal/domain/rag/context_pack.go. -/
def packItems (budget : Nat) : List PackItem → List PackItem
  | []      => []
  | x :: xs =>
    if x.tokens ≤ budget then
      x :: packItems (budget - x.tokens) xs
    else
      packItems budget xs

/-- The packed list never exceeds the requested token budget. -/
theorem packItems_within_budget (budget : Nat) (items : List PackItem) :
    totalTokens (packItems budget items) ≤ budget := by
  induction items generalizing budget with
  | nil =>
    simp [packItems, totalTokens]
  | cons x xs ih =>
    simp only [packItems]
    split
    · next h =>
      simp only [totalTokens]
      have hrest := ih (budget - x.tokens)
      omega
    · exact ih budget

/-- Every kept item comes strictly from the input list (zero fabricated items). -/
theorem packItems_subset (budget : Nat) (items : List PackItem) :
    ∀ x ∈ packItems budget items, x ∈ items := by
  induction items generalizing budget with
  | nil =>
    intro x hx
    simp [packItems] at hx
  | cons y ys ih =>
    intro x hx
    simp only [packItems] at hx
    split at hx
    · rcases List.mem_cons.mp hx with rfl | hmem
      · exact List.mem_cons_self ..
      · exact List.mem_cons_of_mem y (ih (budget - y.tokens) x hmem)
    · exact List.mem_cons_of_mem y (ih budget x hx)

/-- Every emitted evidence reference comes from an input item (zero fabricated refs). -/
theorem packItems_preserves_refs (budget : Nat) (items : List PackItem) (x : PackItem)
    (hx : x ∈ packItems budget items) :
    ∃ y ∈ items, y.refId = x.refId := by
  exact ⟨x, packItems_subset budget items x hx, rfl⟩

/-- With zero budget, only zero-token items can pass through; positive items are excluded. -/
theorem packItems_zero_budget_no_positive (items : List PackItem) (x : PackItem)
    (hx : x ∈ packItems 0 items) :
    x.tokens = 0 := by
  induction items with
  | nil =>
    simp [packItems] at hx
  | cons y ys ih =>
    simp only [packItems] at hx
    split at hx
    · next hy =>
      rcases List.mem_cons.mp hx with rfl | hmem
      · omega
      · have hsub : 0 - y.tokens = 0 := by omega
        rw [hsub] at hmem
        exact ih hmem
    · exact ih hx

end UkarOntology
