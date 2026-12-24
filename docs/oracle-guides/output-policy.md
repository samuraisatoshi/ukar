title: "output policy guide"
namespace: oracle
domain: governance
tags: [output-policy, cardtask, comments, tokens, vault, KB, inline, rationale, output policy]
search_phrases:
  - output policy cardtask comment rules WHY vault KB rationale token
  - output policy no inline rationale vault reference vault://KB cardtask MCP resource
  - output policy errors no WHY in code no card ID in comment

## output-policy

Output Policy defines how agents write code during cardtasks. Every cardtask template includes an Output Policy section with just-in-time instructions.

The core rule is simple: code shows behavior, and the vault stores rationale. Do not repeat scope docs or vault content inside source code.

## comment-rules

Follow these mandatory rules in every cardtask:
- Write comments only as signature godoc or jsdoc. Never write inline rationale.
- Point to durable knowledge with `// See: vault://KB/<topic>`, not a card or cardtask.
- Keep the WHY in this guide and in the vault. Write behavior, not explanation.
- Limit comments to 1 line per symbol.

## vault-references

Use durable references inside code comments:
- Correct: `// See: vault://KB/doing-gate`
- Correct: `// See: vault://12-Scope-Docs/CD-889-doing-gate-adapters.md`
- Incorrect: `// Added for CD-100 flow` (card references go stale)
- Incorrect: `// Handles the case from issue #123` (issue references go stale)

## cardtask-output-policy

These tools add the Output Policy section automatically:
- `cardtask.create`: every new cardtask receives the section.
- `cardtask.decompose`: every generated subtask inherits the policy.

Check presence with `cardtask.get id="CT-001"`. Do not rewrite old tasks. Only new tasks inherit the section.

## mcp-resources-output-policy

- `ukar://output-policy`: MCP resource containing the full policy (read via `ReadMcpResource`).
- `ukar://design-invariants`: Ukar project design invariants.

## errors-output-policy

- Writing WHY inside source code violates output policy and wastes tokens.
- Citing a card ID in a comment creates a stale reference after card deletion.
- Multi-line docstrings are not necessary. Use `// See: vault://KB/<topic>` instead.
- Commenting what the symbol name already says adds zero value. Delete it.

## writing-rule

All agent text follows ASD-STE100 Simplified Technical English. The canonical rule is the Writing rule section of `ukar://agents`. This guide gives the short version.

The rule covers chat replies, cards, docs, commit messages, PR descriptions, and agent-to-agent messages. It also covers tool descriptions, errors, and warnings.

An instruction has 20 words or fewer. A statement has 25 words or fewer. The reply language is English unless the user changes it.
