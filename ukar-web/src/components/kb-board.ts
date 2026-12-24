import { LitElement, html, css, type TemplateResult } from 'lit'
import { customElement, property } from 'lit/decorators.js'
import { sharedStyles } from '../styles/shared'
import type { Card } from '../api/types'
import './kb-board-column'

/** One board column: a status + its label + the cards currently in it. */
export interface BoardColumnView {
  status: string
  label: string
  cards: Card[]
}

/**
 * Board, dumb/presentational: renders the mockup `.board` — N horizontally
 * scrolling `kb-board-column`s. No fetch; `card-open` bubbles up from the
 * columns/cards untouched (composed: true).
 */
@customElement('kb-board')
export class KbBoard extends LitElement {
  static styles = [
    sharedStyles,
    css`
      :host { display: block; }

      .board {
        display: flex;
        gap: var(--sp-4);
        overflow-x: auto;
        padding-bottom: var(--sp-3);
      }
    `,
  ]

  @property({ attribute: false }) columns: BoardColumnView[] = []
  @property({ type: String }) selectedId = ''

  render(): TemplateResult {
    return html`
      <div class="board">
        ${this.columns.map(
          col => html`
            <kb-board-column
              .label=${col.label}
              .cards=${col.cards}
              .selectedId=${this.selectedId}
              .status=${col.status}
              .canCreate=${col.status === 'backlog'}
            ></kb-board-column>
          `,
        )}
      </div>
    `
  }
}

declare global {
  interface HTMLElementTagNameMap { 'kb-board': KbBoard }
}
