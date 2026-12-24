namespace UkarOntology

inductive LifecycleStatus where
  | planned
  | proposed
  | implemented
  | verified
  | drifted
  | deprecated
  deriving DecidableEq, Repr

structure Endpoint where
  kind : String
  id   : String
  deriving DecidableEq, Repr

structure Edge where
  workspace  : String
  fromEp     : Endpoint
  toEp       : Endpoint
  rel        : String
  status     : LifecycleStatus
  targetHash : String
  deriving DecidableEq, Repr

/-- Select workspace-local edges incident to the current frontier. -/
def incidentEdges (ws : String) (frontier : List Endpoint) (graph : List Edge) : List Edge :=
  graph.filter (fun e =>
    decide (e.workspace = ws) && (frontier.contains e.fromEp || frontier.contains e.toEp))

/-- Bounded multi-hop lineage expansion. Terminates on arbitrary cyclic graphs by recursion on `fuel`. -/
def expandLineage (ws : String) (graph : List Edge) : Nat → List Endpoint → List Edge → List Edge
  | 0, _, acc => acc
  | fuel + 1, frontier, acc =>
    let step := incidentEdges ws frontier graph
    let nextFrontier := step.foldl (fun fs e => e.fromEp :: e.toEp :: fs) []
    expandLineage ws graph fuel nextFrontier (acc ++ step)

/-- Drift reconciliation: any active edge whose stored hash disagrees with `currentHash` becomes `drifted`. -/
def reconcileEdgeHash (currentHash : String) (e : Edge) : Edge :=
  match e.status with
  | .implemented | .verified =>
    if e.targetHash != "" && e.targetHash != currentHash then
      { e with status := .drifted }
    else
      e
  | _ => e

/-- Test verification promotion: never revives `drifted`/`deprecated` and refuses stale target hashes. -/
def promoteEdgeOnTest (currentHash : String) (e : Edge) : Edge :=
  match e.status with
  | .planned | .implemented =>
    if e.targetHash != "" && e.targetHash != currentHash then
      { e with status := .drifted }
    else
      { e with status := .verified }
  | _ => e

theorem incidentEdges_preserve_workspace (ws : String) (frontier : List Endpoint) (graph : List Edge) :
    ∀ e ∈ incidentEdges ws frontier graph, e.workspace = ws := by
  intro e he
  simp only [incidentEdges, List.mem_filter, Bool.and_eq_true, decide_eq_true_eq] at he
  exact he.2.1

/-- Unbounded workspace isolation across arbitrary graphs (including cycles) and arbitrary hop counts. -/
theorem lineage_preserves_workspace (ws : String) (graph : List Edge) :
    ∀ (fuel : Nat) (frontier : List Endpoint) (acc : List Edge),
      (∀ e ∈ acc, e.workspace = ws) →
      ∀ e ∈ expandLineage ws graph fuel frontier acc, e.workspace = ws := by
  intro fuel
  induction fuel with
  | zero =>
    intro frontier acc hacc e he
    simpa [expandLineage] using hacc e he
  | succ n ih =>
    intro frontier acc hacc e he
    simp only [expandLineage] at he
    apply ih _ _ _ e he
    intro x hx
    simp only [List.mem_append] at hx
    rcases hx with hx | hx
    · exact hacc x hx
    · exact incidentEdges_preserve_workspace ws frontier graph x hx

/-- After hash reconciliation, no edge can remain `verified` with a stale non-empty target hash. -/
theorem reconcile_no_stale_verified (h : String) (e : Edge) :
    (reconcileEdgeHash h e).status = .verified → e.targetHash = "" ∨ e.targetHash = h := by
  intro hv
  unfold reconcileEdgeHash at hv
  cases hs : e.status <;> simp [hs] at hv
  · by_cases h1 : e.targetHash = ""
    · exact Or.inl h1
    · by_cases h2 : e.targetHash = h
      · exact Or.inr h2
      · simp [h1, h2] at hv
  · by_cases h1 : e.targetHash = ""
    · exact Or.inl h1
    · by_cases h2 : e.targetHash = h
      · exact Or.inr h2
      · simp [h1, h2] at hv

/-- Reconciling the same edge twice against the same hash produces the exact same edge. -/
theorem reconcile_idempotent (h : String) (e : Edge) :
    reconcileEdgeHash h (reconcileEdgeHash h e) = reconcileEdgeHash h e := by
  cases hs : e.status <;> simp [reconcileEdgeHash, hs]
  · by_cases h1 : e.targetHash = "" <;> by_cases h2 : e.targetHash = h <;> simp [h1, h2, hs]
  · by_cases h1 : e.targetHash = "" <;> by_cases h2 : e.targetHash = h <;> simp [h1, h2, hs]

/-- Test promotion can never revive a `drifted` edge without re-analysis. -/
theorem promote_never_revives_drifted (h : String) (e : Edge) :
    e.status = .drifted → (promoteEdgeOnTest h e).status = .drifted := by
  intro hd
  simp [promoteEdgeOnTest, hd]

/-- Newly promoted `verified` edges always have an empty or matching target hash. -/
theorem promote_verified_hash_safe (h : String) (e : Edge) :
    e.status ≠ .verified →
    (promoteEdgeOnTest h e).status = .verified →
    e.targetHash = "" ∨ e.targetHash = h := by
  intro hne hv
  unfold promoteEdgeOnTest at hv
  cases hs : e.status <;> simp [hs] at hv hne
  · by_cases h1 : e.targetHash = ""
    · exact Or.inl h1
    · by_cases h2 : e.targetHash = h
      · exact Or.inr h2
      · simp [h1, h2] at hv
  · by_cases h1 : e.targetHash = ""
    · exact Or.inl h1
    · by_cases h2 : e.targetHash = h
      · exact Or.inr h2
      · simp [h1, h2] at hv

end UkarOntology
