Generate or update .domain-and-rag-ignore in the workspace root.

$ARGUMENTS: optional workspace_id (default: UKAR) or root path.

## Steps

1. Parse $ARGUMENTS:
   - If looks like a path (starts with / or ./): use as root override.
   - Otherwise: treat as workspace_id (default UKAR).

2. Call mcp__ukar-code__domainmap_generate-ignore-file with:
   - workspace_id: from $ARGUMENTS or UKAR
   - root: if path was provided

3. Display the result:
   - Path where the file was written
   - Patterns grouped by source (default / canonical:<lang> / gitignore)

4. Suggest next step: run /domainmap analyze or /rag index to re-index with the new ignore rules.

## Notes

- Overwrites existing .domain-and-rag-ignore (safe — file is always regeneratable).
- Add custom patterns manually after generation; they will be preserved on next generate only if re-added.
- The file is read by both domainmap.analyze and the RAG indexer automatically.
