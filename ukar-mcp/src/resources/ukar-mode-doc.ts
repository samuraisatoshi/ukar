/**
 * Canonical compact task router served as MCP static resource ukar://ukar-mode (CD-HOS-03).
 */

export const UKAR_MODE_DOC = [
  "# ukar-mode — Task Router",
  "",
  "1. Run `kanban_next-step` before any file edit. Change no file unless a card and cardtask are `doing`.",
  "2. Read `ukar://worker-contract` for immutable autonomy and real-surface proof rules.",
  "3. Match the task intent below and load only the playbook and principles you need.",
  "",
  "| Intent | Playbook URI | Primary Principles |",
  "|---|---|---|",
  "| `feature` | `ukar://playbooks/feature` | `boundary-discipline`, `sequence-verifiable-units` |",
  "| `bug-fix` | `ukar://playbooks/bug-fix` | `attack-the-premise`, `prove-it-works` |",
  "| `refactoring` | `ukar://playbooks/refactoring` | `subtract-before-add`, `minimize-reader-load` |",
  "| `investigation` | `ukar://playbooks/investigation` | `measured-evidence-only`, `guard-the-context-window` |",
  "| `perf` | `ukar://playbooks/perf` | `measured-evidence-only`, `prove-it-works` |",
  "| `security` | `ukar://playbooks/security` | `boundary-discipline`, `prove-it-works` |",
  "| `formal-spec` | `ukar://playbooks/formal-spec` | `encode-lessons-in-structure`, `prove-it-works` |",
  "| `shipping` | `ukar://playbooks/shipping` | `never-block-on-the-human`, `sequence-verifiable-units` |",
  "",
  "4. Before commit or review, apply the pre-PR `unslop` and `no-comments` gate in `ukar://output-policy`.",
  "5. Record an independent `Author != Judge` verdict (`kanban.patch-verdict-record`) and run `kanban.stack-verify` before landing.",
  "6. After compaction, run `context.compact-resume`. Log failed approaches via `context.failed-attempt-record` to avoid loops.",
].join("\n");
