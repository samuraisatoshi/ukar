/**
 * Canonical UKAR output policy for all coding tasks, served as the MCP
 * resource `ukar://output-policy` (CD-886/888/890/892).
 * Read on demand via ReadMcpResourceTool — keeps policy out of every
 * session context until an agent fetches it.
 * Principle: Code = behavior. Vault = rationale.
 */

export const OUTPUT_POLICY_DOC = `UKAR Output Policy — apply on every coding task.

WRITING RULE
- All agent text follows ASD-STE100 English. The canonical text is the Writing rule section of ukar://agents. Tool descriptions, errors and warnings follow it too.

OUTPUT POLICY
- Comments: godoc/jsdoc signature only — never inline rationale
- Style: present tense; no redundancy (don't describe what the name says); document optional param defaults; document protected methods and subclass contract on inheritable types
- Reference if needed: // See: vault://KB/<topic>  (durable KB entry, not card/task)
- WHY lives in the scope doc and the vault — write behavior, not explanation

DESIGN INVARIANTS
- Deep module: hide complexity, expose simplicity — interface grows = abstraction is wrong
- Strategic over tactical: a working patch = design debt; stop and redesign if it feels hacky
- Broken window: leave every file better than you found it
- Change amplification: >3 files touched = stop, decompose or redesign
- Cognitive load: change understandable without reading >2 other files
See: vault://KB/design-invariants  (full: ukar://design-invariants)

VALIDATION CHECKLIST
- [ ] Each postcondition verified independently
- [ ] Module interface simpler than its implementation
- [ ] No new complexity without justification · LOC ≤ 550
- [ ] No inline rationale comments · build passes · tests pass

TOOL OUTPUT (receipt and reference contract; guide: tool-output-contract)
- Use receipts and references: a mutation answers {ok,id,status|n,rev}; keep the ref, not the payload
- Read by range (offset/limit, cursor); never read a whole file to find one symbol
- Call ref_read {ref, offset, limit} for the rest of a cut result or a ref:<kind>:<id>
- Do not repeat a call: a repeat inside 10 calls answers {unchanged, same_as_call}
- Use fresh=true only after a compaction or an outside change to the same object
- Ask for full=true (or max_chars) only when you need the whole payload

PRE-PR UNSLOP AND NO-COMMENTS GATE
- Delete dead code, unused flags, and temporary debug output before commit.
- Strip inline narration comments; keep only godoc/jsdoc signatures and durable vault references.
- Replace vague prose with measured facts, file paths, and command results.
- Verify the diff touches only files scoped to the active card.`;
