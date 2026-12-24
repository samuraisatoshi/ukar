---
description: Adds or updates an Oracle guide section with a lint gate, automatic template, and reindex
---
# oracle-artifact-add

Add or update a section in an Oracle guide. This workflow runs a lint gate, applies a template, and reindexes the guide.

## Input

The tool name, concept, or domain to document (for example: `workspace_cloud-project_add`, `iac config error`, `cardtask FSM`).

## Required workflow

### 1. Resolve the guide file

Find the correct file in `docs/oracle-guides/` for the artifact category:
- Workspace or context → `workspace.md`
- Kanban, cards, sprints, or cardtasks → `cardtask.md` or the kanban guide
- IaC, deploy, or infra → the matching guide
- Errors and HTTP codes → `errors-reference.md`

If the file does not exist, call `oracle.scaffold` first with the correct `name` and `domain`.
Valid domains are `tools`, `governance`, `workflows`, `patterns`, and `errors`.

```
oracle.scaffold name="<slug>" domain="<domain>" description="<title>"
```

### 2. Read the guide file

Read the file with `mcp__ukar-code__file_read path="docs/oracle-guides/<file>.md"`:
- Confirm the `domain` value in the frontmatter.
- Check whether the section already exists to prevent duplicates.
- Review the format of existing sections.

### 3. Pre-write lint gate — mandatory checks

Check all criteria below before you write. If any criterion fails, block the write immediately.

**Slug (heading)**:
- Match the regex `^[a-z][a-z0-9-]*(\.[a-z][a-z0-9-]*)*$`.
- Do not use uppercase letters, underscores, spaces, or special characters.
- For `domain=tools`, do not use a bare canonical suffix (`-parameters`, `-example`, `-errors`, `-antipatterns`) without the tool name prefix.

**Section content** (hybrid style, CD-1235):
- Do not use bullets (`- `, `* `) in any section.
- Do not use ALL CAPS labels with colons (`PARAMETERS:`, `EXAMPLE:`, `RETURN:`) in any section.
- Do not add blank lines between paragraphs.
- Use fenced code blocks (` ``` `) only in `-example` sections.
- Code is cheaper in tokens and more precise for LLM consumers, and `-example` is not a top retrieval match.
- Do not use fenced code blocks in overview, `-parameters`, `-errors`, or `-antipatterns` sections. Those sections contain dense prose.
- Target 3 to 6 non-empty body lines for prose sections. `-example` sections have no line limit.
  - Fewer than 3 lines: WARNING — the section may lack context.
  - More than 6 lines: WARNING — split the prose section into canonical subsections.

If the lint gate fails, report the exact failed criterion and offending text. Write nothing.

### 4. Domain template

Use the `domain:` value from the guide frontmatter:

- **tools**: Give each tool five canonical sections. When you add an overview (`## tool-name`), check for `-parameters`, `-example`, `-errors`, and `-antipatterns`. Suggest creating any missing sections next.
- **governance**: Include rule, rationale, and examples.
- **workflows**: Include step-by-step instructions and examples.
- **patterns**: Include implementation details and tradeoffs.
- **errors**: Include resolution and prevention.

Match the section content to the domain template. Use one dense paragraph with inline parameters for `tools`. Use explanatory prose for `governance`, `workflows`, `patterns`, and `errors`.

### 5. Write the section

Append the section after the last line with `mcp__ukar-code__file_edit-lines`. Never overwrite existing sections.

Format:
```
## <slug>

<single dense English paragraph with inline parameters, expected return value, call example, and common errors>
```

### 6. Post-write lint gate

Run `oracle.audit` on the guides directory to confirm zero violations:
```
oracle.audit
```
If `oracle.audit` reports violations, find the cause and revert or fix it before you continue.

### 7. Reindex

Call `rag_oracle-index` with the updated document. This runs incremental per-guide indexing, not a global reindex.
The handler uses `OracleChunker`. It splits the `.md` file into canonical chunks on `## ` headings.
It also extracts frontmatter metadata (`search_phrases`, `tags`, `related_tools`, and `chunk_type`).
Use the canonical doc ID `oracle-guide-<slug>`. This matches full `oracle.reindex` (`internal/app/oracle/reindex_service.go`, `"oracle-guide-"+basename`).
An `id` without the prefix creates a duplicate entry in the index. The upsert targets chunk IDs and does not delete the other doc ID:
```
rag_oracle-index documents=[{id: "oracle-guide-<slug>", source: "docs/oracle-guides/<file>.md", text: "<full file content>"}]
```

### 8. Structured output

Report this JSON structure to the user:
```
{
  file: "docs/oracle-guides/<file>.md",
  section: "## <slug>",
  lint_result: "passed" | "blocked: <reason>",
  audit_violations: 0,
  indexed: true | false,
  warnings: ["<warning if chunk is outside 3-6 lines>"]
}
```

## Well-formed section example (domain=tools)

```
## workspace-cloud-project-add

workspace_cloud-project_add links a cloud project ID to an Ukar workspace. It requires workspaceId (string, required), projectId (string, required), provider (string: gcp | aws | azure, required), and env (string, required). Optional isDefault (bool) marks the default project for the env. It returns the updated workspace. Example: workspace_cloud-project_add workspaceId="acme-api" projectId="acme-api-prod" provider="gcp" env="prod" isDefault=true. To unlink, call workspace_cloud-project_remove with workspaceId, projectId, and env.
```

## Validation checklist

Confirm all items before you report success:
- [ ] The slug matches the regex (no uppercase letters, underscores, or spaces).
- [ ] The content is one paragraph without bullets or labels.
- [ ] The chunk contains 3 to 6 prose lines.
- [ ] `oracle.audit` returns 0 violations.
- [ ] You call `rag_oracle-index` with `id="oracle-guide-<slug>"` (canonical doc ID, no duplicate).
