import { LitElement, html, css, type TemplateResult } from 'lit'
import { customElement, property } from 'lit/decorators.js'
import { sharedStyles } from '../styles/shared'
import type { GateMeta, GitStateView, TokenInfo } from './board-types'
import { formatCompact } from '../format'

/**
 * Card meta rows (epic/sprint, depends-on, git state, gates, tokens).
 * Dumb component: props in, no fetch. Ported from mockup `.metarow`/`.gitline`/
 * `.gate-mini` (§1.6 of the decomposition spec).
 */
@customElement('kb-card-meta')
export class KbCardMeta extends LitElement {
  static styles = [
    sharedStyles,
    css`
      :host {
        display: block;
      }

      .metarow {
        display: flex;
        align-items: baseline;
        gap: var(--sp-3);
        padding: var(--sp-2) 0;
        font-family: var(--font-mono);
        font-size: 11.5px;
        border-bottom: 1px solid var(--border-dim);
      }
      .metarow:last-child {
        border-bottom: 0;
      }
      .metarow .mk {
        color: var(--text-muted);
        min-width: 96px;
        text-transform: uppercase;
        letter-spacing: 0.08em;
        font-size: 9.5px;
      }
      .metarow .mv {
        color: var(--text-secondary);
      }
      .metarow .mv b {
        color: var(--text-primary);
        font-weight: 500;
      }
      .gitline {
        display: flex;
        align-items: center;
        gap: var(--sp-2);
        font-family: var(--font-mono);
        font-size: 11px;
      }
      .gstep {
        display: flex;
        align-items: center;
        gap: var(--sp-1);
        color: var(--text-muted);
      }
      .gstep.on {
        color: var(--good);
      }
      .gsep {
        color: var(--border);
      }
      .gate-mini {
        display: flex;
        align-items: center;
        gap: var(--sp-2);
        font-family: var(--font-mono);
        font-size: 11px;
        color: var(--text-secondary);
      }
      .gate-mini .ph {
        color: var(--text-muted);
        font-size: 9px;
        text-transform: uppercase;
        border: 1px solid var(--border);
        border-radius: 3px;
        padding: 0 4px;
      }
      .req {
        color: var(--live);
        font-size: 9px;
      }
      .auto {
        color: var(--accent);
        font-size: 9px;
      }
    `,
  ]

  @property({ type: String }) epic = ''
  @property({ type: String }) sprint = ''
  @property({ type: Array, attribute: false }) dependsOn: string[] = []
  @property({ type: Object, attribute: false }) gitState: GitStateView | null = null
  @property({ type: Array, attribute: false }) gates: GateMeta[] = []
  @property({ type: Object, attribute: false }) tokens: TokenInfo | null = null

  private _renderGitline(): TemplateResult | string {
    const g = this.gitState
    if (!g) return '—'
    return html`
      <div class="gitline">
        <span class="gstep ${g.committed ? 'on' : ''}">● commit ${g.committed || '—'}</span>
        <span class="gsep">→</span>
        <span class="gstep ${g.pushed ? 'on' : ''}">● push</span>
        <span class="gsep">→</span>
        <span class="gstep ${g.merged ? 'on' : ''}">● merge</span>
      </div>
    `
  }

  private _renderGates(): TemplateResult | string {
    if (!this.gates?.length) return '—'
    return html`
      ${this.gates.map(
        g => html`
          <div class="gate-mini">
            <span class="ph">${g.phase}</span>${g.name}
            ${g.required ? html`<span class="req">required</span>` : ''}
            ${g.auto ? html`<span class="auto">auto</span>` : ''}
          </div>
        `
      )}
    `
  }

  render(): TemplateResult {
    const hasEpicSprint = !!(this.epic || this.sprint)
    const epicSprint = hasEpicSprint ? html`<b>${this.epic}</b> · ${this.sprint}` : '—'
    const deps = this.dependsOn?.length ? this.dependsOn.join(' · ') : '—'
    const tok = this.tokens && this.tokens.recordCount > 0
      ? html`<b>${formatCompact(this.tokens.totalInput + this.tokens.totalOutput)}</b> tokens (in ${formatCompact(this.tokens.totalInput)} · out ${formatCompact(this.tokens.totalOutput)}) · US$${this.tokens.costUsd.toFixed(2)}`
      : '—'
    return html`
      <div class="metarow"><span class="mk">Epic · Sprint</span><span class="mv">${epicSprint}</span></div>
      <div class="metarow"><span class="mk">Depends on</span><span class="mv">${deps}</span></div>
      <div class="metarow"><span class="mk">Git state</span><span class="mv">${this._renderGitline()}</span></div>
      <div class="metarow"><span class="mk">Gates</span><span class="mv">${this._renderGates()}</span></div>
      <div class="metarow"><span class="mk">Tokens</span><span class="mv">${tok}</span></div>
    `
  }
}

declare global {
  interface HTMLElementTagNameMap {
    'kb-card-meta': KbCardMeta
  }
}
