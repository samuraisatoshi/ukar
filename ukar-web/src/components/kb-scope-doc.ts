import { LitElement, html, css, type TemplateResult } from 'lit'
import { customElement, property } from 'lit/decorators.js'
import { unsafeHTML } from 'lit/directives/unsafe-html.js'
import { sharedStyles } from '../styles/shared'
import type { ScopeDoc } from './board-types'

function escapeHtml(s: string): string {
  return s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;')
}

/** Inline subset: `` `code` `` → <code>, `**bold**` → <strong>. Runs after escaping. */
function inline(s: string): string {
  return escapeHtml(s)
    .replace(/`([^`]+)`/g, '<code>$1</code>')
    .replace(/\*\*([^*]+)\*\*/g, '<strong>$1</strong>')
}

/**
 * Simplified markdown → HTML subset, reimplemented verbatim from the
 * mockup's `mdToHtml`: `## ` → `<h4>`, `- `/`N. ` → `<ul><li>`, inline
 * `` `code` ``/`**bold**`, everything else → `<p>`. No H1/H3, tables, or
 * blockquotes — the visual contract depends on this exact subset, not a
 * generic markdown parser.
 */
function mdToHtml(md: string): string {
  const lines = md.split('\n')
  let out = ''
  let inList = false
  const closeList = () => {
    if (inList) {
      out += '</ul>'
      inList = false
    }
  }
  for (const raw of lines) {
    const line = raw.trim()
    if (line === '') {
      closeList()
      continue
    }
    if (line.startsWith('## ')) {
      closeList()
      out += `<h4>${inline(line.slice(3))}</h4>`
      continue
    }
    const item = line.match(/^(?:-\s+|\d+\.\s+)(.*)$/)
    if (item) {
      if (!inList) {
        out += '<ul>'
        inList = true
      }
      out += `<li>${inline(item[1])}</li>`
      continue
    }
    closeList()
    out += `<p>${inline(line)}</p>`
  }
  closeList()
  return out
}

/**
 * Card scope-doc renderer. Dumb/presentational: renders the mockup
 * `.scopemd` — optional frontmatter header (`.fm`) + markdown body through
 * the local `mdToHtml` subset. Ported from §1.6 of the decomposition spec.
 */
@customElement('kb-scope-doc')
export class KbScopeDoc extends LitElement {
  static styles = [
    sharedStyles,
    css`
      :host {
        display: block;
      }

      .scopemd {
        background: var(--bg-base);
        border: 1px solid var(--border-dim);
        border-radius: var(--radius-md);
        padding: var(--sp-4);
        max-height: 280px;
        overflow: auto;
      }
      .scopemd .fm {
        font-family: var(--font-mono);
        font-size: 9.5px;
        color: var(--text-muted);
        border-bottom: 1px solid var(--border-dim);
        padding-bottom: var(--sp-2);
        margin-bottom: var(--sp-3);
        display: flex;
        gap: var(--sp-3);
        flex-wrap: wrap;
      }
      .scopemd h4 {
        font-family: var(--font-display);
        font-size: 12px;
        color: var(--accent);
        margin: var(--sp-4) 0 var(--sp-2);
        letter-spacing: 0.02em;
      }
      .scopemd h4:first-child {
        margin-top: 0;
      }
      .scopemd p {
        font-size: 12px;
        color: var(--text-secondary);
        line-height: 1.6;
        margin-bottom: var(--sp-2);
      }
      .scopemd li {
        font-size: 12px;
        color: var(--text-secondary);
        line-height: 1.55;
        margin: 2px 0 2px 16px;
      }
      .scopemd code {
        font-family: var(--font-mono);
        font-size: 10.5px;
        background: var(--bg-hover);
        color: var(--accent);
        padding: 1px 4px;
        border-radius: 3px;
      }
      .scopemd strong {
        color: var(--text-primary);
        font-weight: 600;
      }
    `,
  ]

  @property({ type: Object, attribute: false }) scope: ScopeDoc | null = null

  render(): TemplateResult {
    const s = this.scope
    if (!s || !s.markdown) {
      return html`<div class="kb-empty">No scope doc attached (ScopeDoc is empty).</div>`
    }
    return html`
      <div class="scopemd">
        ${s.frontmatter
          ? html`<div class="fm">
              ${Object.entries(s.frontmatter).map(([k, v], i) => html`${i > 0 ? ' · ' : ''}${k}: ${v}`)}
            </div>`
          : ''}
        ${unsafeHTML(mdToHtml(s.markdown))}
      </div>
    `
  }
}

declare global {
  interface HTMLElementTagNameMap {
    'kb-scope-doc': KbScopeDoc
  }
}
