Act as a Tech Lead guardian for the current workspace. Parse `$ARGUMENTS` to determine which subcommand to run: `review`, `gate`, or `debt`. If $ARGUMENTS is empty, show usage.

---

## Usage

```
/tech-lead-ukar review <CD-XXX>       — impact assessment + DDD/SOLID validation of card-tasks
/tech-lead-ukar gate <CD-XXX>         — orchestrate code-reviewer + conformance-check before PR
/tech-lead-ukar debt <description>    — log a tech-debt card in the backlog
```

---

## Subcommand: review

The card ID is the first argument after "review".

1. Call `domainmap-impact card_id="<CD-XXX>"` to list entities, modules, and cross-module edges that will change.
2. Call `cardtask-list card_id="<CD-XXX>"` to get the decomposed tasks.
3. For each card-task, evaluate against these criteria:
   - **Single Responsibility**: does this task do exactly one thing?
   - **Open/Closed**: does it extend via abstraction rather than modifying existing types?
   - **DDD alignment**: does the task respect bounded context boundaries? No leaking domain logic into infra?
   - **Coupling risk**: does the impact list reveal unexpected cross-context dependencies?
4. Produce a structured report:
   ```
   ## Impact Assessment — <CD-XXX>
   ### Entities/modules affected
   <list from domainmap_impact>

   ### Task-by-task evaluation
   | Task | SOLID concerns | DDD concerns | Risk |
   |------|---------------|--------------|------|
   ...

   ### Recommendations
   <actionable suggestions — not blockers>
   ```
5. Do NOT block or move the card. Surface the report for the user to decide.

---

## Subcommand: gate

The card ID is the first argument after "gate".

1. Call `domainmap-conformance-check card_id="<CD-XXX>"` to detect domain model violations.
2. Spawn a `code-reviewer` agent (use the Agent tool with `subagent_type: "code-reviewer"`) with this prompt:
   > "Review the changes for card <CD-XXX> on branch `dev`. Check for: SOLID violations, DDD boundary leaks, security issues (OWASP Top 10), and the 550-line file limit. Report findings as: [BLOCKER] must fix before PR | [WARNING] should fix | [INFO] consider. Be concise."
3. Collect both results and present a unified gate report:
   ```
   ## Tech Lead Gate — <CD-XXX>
   ### Conformance check
   <pass/fail + violations if any>

   ### Code review findings
   <BLOCKER / WARNING / INFO items>

   ### Gate decision
   ✅ PASS — ready for PR  |  ❌ FAIL — address blockers first
   ```
4. If there are BLOCKERs: recommend not advancing to PR. Do not force-block — the user decides.
5. If all clear: confirm the card is ready for PR and suggest `git push` + PR creation.

---

## Subcommand: debt

The debt description is everything after "debt" in $ARGUMENTS.

1. Call `kanban-card-create` with:
   - title: `tech-debt: <description>`
   - priority: `low`
   - description: brief explanation of the debt and its origin
2. Report the new card ID and title.
3. Optionally ask: "Should I assign this to a future sprint or leave it in backlog?"

---

## Notes

- This skill **guides** — it never hard-blocks. Governance gates (kanban-next-step) enforce hard constraints; this skill adds technical depth on top.
- `domainmap-impact` and `domainmap-conformance-check` require the domain map to be indexed. If they return empty, remind the user to run `domainmap-rag-index`.
- When spawning the code-reviewer agent, pass the branch name and card ID explicitly so the agent has full context.
- Tech-debt cards created by this skill should be reviewed in the next sprint planning (`/scrum-master-ukar plan`).
