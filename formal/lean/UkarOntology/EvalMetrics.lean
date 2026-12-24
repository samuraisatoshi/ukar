namespace UkarOntology

/-- Scaled permille (0..1000) recall calculation matching internal/domain/evals/metrics.go. -/
def recallPermille (hits expected : Nat) : Nat :=
  if expected = 0 then 1000
  else min 1000 ((hits * 1000) / expected)

/-- Recall permille is strictly bounded in [0, 1000]. -/
theorem recallPermille_bounded (hits expected : Nat) :
    recallPermille hits expected ≤ 1000 := by
  unfold recallPermille
  split
  · omega
  · exact Nat.min_le_left 1000 _

/-- Scaled permille (0..1000) evaluation metrics record. -/
structure EvalScores where
  rScore : Nat
  mScore : Nat
  gScore : Nat
  eScore : Nat
  tScore : Nat
  deriving DecidableEq, Repr

/-- Evaluation gate passes iff every single metric meets or exceeds its threshold. -/
def evalGatePass (s t : EvalScores) : Bool :=
  (s.rScore ≥ t.rScore) &&
  (s.mScore ≥ t.mScore) &&
  (s.gScore ≥ t.gScore) &&
  (s.eScore ≥ t.eScore) &&
  (s.tScore ≥ t.tScore)

/-- Soundness of the CI evaluation gate. -/
theorem evalGatePass_sound (s t : EvalScores) (h : evalGatePass s t = true) :
    s.rScore ≥ t.rScore ∧
    s.mScore ≥ t.mScore ∧
    s.gScore ≥ t.gScore ∧
    s.eScore ≥ t.eScore ∧
    s.tScore ≥ t.tScore := by
  simp only [evalGatePass, Bool.and_eq_true, decide_eq_true_eq] at h
  exact ⟨h.1.1.1.1, h.1.1.1.2, h.1.1.2, h.1.2, h.2⟩

/-- Minimal representation of a generated MCP harness env entry. -/
structure EnvEntry where
  key : String
  val : String
  deriving DecidableEq, Repr

/-- Registrar config generator emits only UKAR_CORE_URL (never UKAR_WORKSPACE_ID). -/
def buildRegistrarEnv (baseUrl : String) : List EnvEntry :=
  [⟨"UKAR_CORE_URL", baseUrl⟩]

/-- Multi-workspace safety theorem: buildRegistrarEnv never pins UKAR_WORKSPACE_ID. -/
theorem registrar_no_global_workspace_pin (baseUrl : String) :
    ∀ e ∈ buildRegistrarEnv baseUrl, e.key ≠ "UKAR_WORKSPACE_ID" := by
  intro e he
  simp only [buildRegistrarEnv, List.mem_singleton] at he
  subst he
  simp

end UkarOntology
