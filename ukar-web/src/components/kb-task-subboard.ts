import { LitElement, html, css, type TemplateResult } from 'lit'
import { customElement, property } from 'lit/decorators.js'
import { sharedStyles } from '../styles/shared'
import type { CardTaskSummary, CardTaskStatus } from '../api/cardtasks'
import './kb-task-card'

/** Fixed sub-board columns (status → header label), per the mockup. */
const STCOLS: [CardTaskStatus, string][] = [
  ['draft', 'Draft'],
  ['ready', 'Ready'],
  ['doing', 'Doing'],
  ['validated', 'Validated'],
  ['integrated', 'Integrated'],
]

/**
 * Sub-board of a card's decomposed card-tasks. Dumb/presentational: renders
 * the mockup `.subboard` — 5 fixed status columns, each stacking
 * `kb-task-card`s. Ported from §1.7 of the decomposition spec.
 */
@customElement('kb-task-subboard')
export class KbTaskSubboard extends LitElement {
  static styles = [
    sharedStyles,
    css`
      :host {
        display: block;
      }

      .subboard {
        display: grid;
        grid-template-columns: repeat(5, 1fr);
        gap: var(--sp-2);
        margin-top: var(--sp-2);
      }
      .stcol {
        background: var(--bg-base);
        border: 1px solid var(--border-dim);
        border-radius: var(--radius-md);
        padding: var(--sp-2);
        min-height: 78px;
      }
      .stcol .sth {
        font-family: var(--font-mono);
        font-size: 8.5px;
        letter-spacing: 0.08em;
        text-transform: uppercase;
        color: var(--text-muted);
        display: flex;
        justify-content: space-between;
        margin-bottom: var(--sp-2);
      }
      @media (max-width: 960px) {
        .subboard {
          grid-template-columns: 1fr 1fr;
        }
      }
    `,
  ]

  @property({ type: Array, attribute: false }) tasks: CardTaskSummary[] = []
  @property({ type: String }) selectedTaskId = ''

  render(): TemplateResult {
    if (this.tasks.length === 0) {
      return html`<div class="kb-empty">No decomposed card-tasks (cardtask_decompose).</div>`
    }
    return html`
      <div class="subboard">
        ${STCOLS.map(([status, label]) => {
          const inCol = this.tasks.filter(t => t.status === status)
          return html`
            <div class="stcol">
              <div class="sth"><span>${label}</span><span>${inCol.length}</span></div>
              ${inCol.map(
                t => html`
                  <kb-task-card .task=${t} ?selected=${t.id === this.selectedTaskId}></kb-task-card>
                `,
              )}
            </div>
          `
        })}
      </div>
    `
  }
}

declare global {
  interface HTMLElementTagNameMap {
    'kb-task-subboard': KbTaskSubboard
  }
}
