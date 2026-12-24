/**
 * Canonical UKAR design invariants vocabulary, served as the MCP
 * resource `ukar://design-invariants` (CD-891/892).
 * Read on demand via ReadMcpResourceTool — keeps design guidance out of
 * every session context until an agent fetches it.
 */

export const DESIGN_INVARIANTS_DOC = `UKAR Design Invariants — apply on every structural decision.

DEEP MODULE (Ousterhout)
Simple interface, rich hidden functionality. Interface cost paid once; hidden complexity benefits every caller.
In UKAR: CardService.Move(ctx, id, to) hides FSM + 5 gate checks behind one method.
Smell: interface grows faster than functionality → abstraction is wrong, split it.

CHANGE AMPLIFICATION (Ousterhout / Brooks)
One logical change requires edits in >3 files → design failed to localize change.
In UKAR: adding a gate touches errors_ports.go + one *_gate.go + one adapter. Stop there.
Signal: >3 files touched = decompose the task or redesign the seam.

SOFTWARE ENTROPY / BROKEN WINDOW (Thomas & Hunt)
Each tactical shortcut compounds across cardtasks = unmaintainable.
Rule: leave every file better than you found it. One broken window grants permission for ten more.
In UKAR: a // TODO: fix later IS a broken window.

TACTICAL vs STRATEGIC (Brooks)
Tactical: make it work now — adds a conditional, pays interest forever.
Strategic: invest 10–15% extra time in clean structure — pays compound returns.
Default: strategic. Justify tactical with force=true + reason (same pattern as gate bypass).

COGNITIVE LOAD (Ousterhout)
How much must a reader hold in working memory before making a safe change?
Target: change understandable without reading >2 other files.
Signal: >3 "where is X?" queries in one cardtask = cognitive load too high → decompose or deepen.

SHALLOW MODULE (anti-pattern)
Complex interface, little hidden functionality. Calling code more complex than called code.
In UKAR: a handler calling 8 service methods IS shallow. Extract the logic into a deep service.

Full reference: vault://KB/design-invariants`;
