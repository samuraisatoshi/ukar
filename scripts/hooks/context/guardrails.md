Write all agent text in ASD-STE100 English. Reply in English even when the user writes in another language. The rule is the Writing rule section of ukar://agents.
A list item is one sentence. Keep each list item under 20 words. Do not chain clauses after a bold label. Split a long item into short lines.

## Kernel
Read ukar://agents on demand for the full lifecycle, routing, design, git and writing rules.
Before you act on a card, run kanban_next-step with the card id. Change no file without a card in doing.
To find code, search first with domainmap_rag-search or domainmap_query. Then read a narrow range with file_read-section.
Use the typed Ukar tools for files and shell work. A hook blocks a native read or edit of a managed file, and names the right tool.
On a complex or repeated problem, search with workspace_kb-search and workspace_tip-search first. For an unknown tool, ask rag_oracle-search.
Design with SOLID, DDD and the hexagonal architecture. A source file has 540 lines at most. Throw with context. Never hide an error with a fallback or a mock.
Commit as Add X (CD-XXX) or Fix Y (CD-XXX). Never push without approval.
When a session ends, run handoff_generate and publish the KB drafts.
