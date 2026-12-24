import { toolPost } from './client'

interface ReadRawResp {
  content: string
}

interface ReadFrontmatterResp {
  Path: string
  Data: Record<string, unknown>
}

/**
 * Strips a leading YAML frontmatter block (`---\n...\n---\n`) from a vault
 * document's raw text — vault.read-raw returns the file verbatim (CD-WEB-024)
 * and the frontmatter is rendered separately (kb-scope-doc's `.fm` row), so
 * leaving it in the body would both duplicate it and break kb-scope-doc's
 * markdown subset, which has no YAML support.
 */
function stripFrontmatter(raw: string): string {
  const m = /^---\r?\n[\s\S]*?\r?\n---\r?\n?/.exec(raw)
  return m ? raw.slice(m[0].length) : raw
}

/** Frontmatter values rendered as the `.fm` row must be short strings, not objects/arrays. */
function stringifyFrontmatter(data: Record<string, unknown>): Record<string, string> {
  const out: Record<string, string> = {}
  for (const [k, v] of Object.entries(data)) {
    out[k] = typeof v === 'string' ? v : JSON.stringify(v)
  }
  return out
}

export const VaultAPI = {
  /**
   * Reads a vault document's body (frontmatter stripped) + frontmatter, for
   * kb-scope-doc. Returns null when the path is empty (Card.ScopeDoc unset —
   * never call the backend for an empty path, it 400s) or when either read
   * fails (deleted/moved doc, vault misconfigured) — the empty state belongs
   * to the UI, not a thrown error from opening a card.
   */
  async readScopeDoc(path: string): Promise<{ markdown: string; frontmatter?: Record<string, string> } | null> {
    if (!path) return null
    try {
      const [raw, fm] = await Promise.all([
        toolPost<ReadRawResp>('vault.read-raw', { path }),
        toolPost<ReadFrontmatterResp>('vault.read-frontmatter', { path }).catch(() => null),
      ])
      return {
        markdown: stripFrontmatter(raw.content),
        frontmatter: fm?.Data ? stringifyFrontmatter(fm.Data) : undefined,
      }
    } catch {
      return null
    }
  },
}
