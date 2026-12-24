import { LitElement, html, css, type TemplateResult } from 'lit'
import { customElement, property } from 'lit/decorators.js'
import { sharedStyles } from '../styles/shared'
import type { Criterion } from '../api/types'

/**
 * Acceptance criteria list for a card. Dumb component: props in, no fetch.
 * Ported from mockup `.ac` (§1.6 of the decomposition spec).
 */
@customElement('kb-acceptance-criteria')
export class KbAcceptanceCriteria extends LitElement {
  static styles = [
    sharedStyles,
    css`
      :host {
        display: block;
      }

      .ac {
        display: flex;
        align-items: flex-start;
        gap: var(--sp-3);
        padding: var(--sp-2) 0;
        font-size: 12.5px;
        color: var(--text-secondary);
        border-bottom: 1px solid var(--border-dim);
      }
      .ac:last-child {
        border-bottom: 0;
      }
      .ac .box {
        width: 15px;
        height: 15px;
        border-radius: 4px;
        flex: 0 0 auto;
        margin-top: 1px;
        border: 1.5px solid var(--border);
        display: flex;
        align-items: center;
        justify-content: center;
        font-size: 10px;
      }
      .ac.met .box {
        background: color-mix(in srgb, var(--good) 20%, transparent);
        border-color: var(--good);
        color: var(--good);
      }
    `,
  ]

  @property({ type: Array, attribute: false }) criteria: Criterion[] = []

  render(): TemplateResult {
    if (!this.criteria?.length) {
      return html`<div class="kb-empty">Acceptance criteria appear after the card is groomed (≥2, IsGroomed).</div>`
    }
    return html`
      ${this.criteria.map(
        c => html`
          <div class="ac ${c.Met ? 'met' : ''}">
            <div class="box">${c.Met ? '✓' : ''}</div>
            <span>${c.Description}</span>
          </div>
        `
      )}
    `
  }
}

declare global {
  interface HTMLElementTagNameMap {
    'kb-acceptance-criteria': KbAcceptanceCriteria
  }
}
