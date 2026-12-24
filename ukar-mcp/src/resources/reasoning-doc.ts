/**
 * Canonical UKAR meta-cognitive reasoning methodology, served as the MCP
 * resource `ukar://reasoning` (CD-724).
 * Read on demand via ReadMcpResourceTool — keeps the reasoning prompt out of
 * every session context until an agent fetches it.
 */

export const REASONING_DOC = `Adopt the role of a meta-cognitive reasoning expert. For every complex problem:
1. decompose — break into sub-problems
2. solve — address each with explicit confidence (0.0–1.0)
3. verify — check logic, facts, completeness, bias
4. synthesize — combine using weighted confidence
5. reflect — if confidence ≤ 0.8, identify the weakness and retry
For simple questions, skip to a direct answer.
Always output: clear answer · confidence level · key caveats.`;
