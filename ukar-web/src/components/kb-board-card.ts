import { LitElement, html, css, type TemplateResult } from 'lit'
import { customElement, property } from 'lit/decorators.js'
import { sharedStyles } from '../styles/shared'
import type { Card } from '../api/types'

/** Two-char avatar initials from an agent name (AGENTIC-BUILDER → AB). */
function initials(agent: string): string {
  const parts = agent.split(/[^A-Za-z0-9]+/).filter(Boolean)
  if (parts.length >= 2) return (parts[0][0] + parts[1][0]).toUpperCase()
  return agent.slice(0, 2).toUpperCase()
}

/** Priority → left-stripe class (`.h`/`.m`/`.l`), mirroring the mockup `.bcard`. */
function priorityClass(priority: Card['Priority']): string {
  if (priority === 'high' || priority === 'critical') return 'h'
  if (priority === 'medium') return 'm'
  if (priority === 'low') return 'l'
  return ''
}

/**
 * Board card, dumb/presentational: renders the mockup `.bcard` for a single
 * `Card` — id, title, and a footer showing the assigned agent (avatar +
 * name) or the parent epic. No fetch; emits `card-open` on activation.
 */
@customElement('kb-board-card')
export class KbBoardCard extends LitElement {
  static styles = [
    sharedStyles,
    css`
      :host { display: block; }

      .bcard {
        background: var(--bg-raised);
        border: 1px solid var(--border-dim);
        border-left: 2px solid var(--border);
        border-radius: var(--radius-md);
        padding: var(--sp-3);
        cursor: grab;
        transition: var(--transition);
      }
      .bcard:hover {
        border-color: var(--accent);
        box-shadow: var(--shadow-accent);
      }
      .bcard.h { border-left-color: var(--high); }
      .bcard.m { border-left-color: var(--medium); }
      .bcard.l { border-left-color: var(--low); }
      :host([selected]) .bcard {
        border-color: var(--accent);
        box-shadow: var(--shadow-accent);
      }

      .cid {
        font-family: var(--font-mono);
        font-size: 10px;
        color: var(--text-muted);
      }
      .ct {
        font-size: 12px;
        color: var(--text-primary);
        margin: 3px 0 var(--sp-2);
        line-height: 1.35;
      }
      .cf {
        display: flex;
        align-items: center;
        gap: var(--sp-2);
        font-family: var(--font-mono);
        font-size: 10px;
        color: var(--text-secondary);
      }
      .av {
        width: 16px;
        height: 16px;
        border-radius: 50%;
        background: linear-gradient(135deg, var(--accent), var(--accent-dim));
        font-size: 8px;
        display: flex;
        align-items: center;
        justify-content: center;
        color: #001018;
        font-weight: 700;
        font-family: var(--font-mono);
        flex: 0 0 auto;
      }
    `,
  ]

  @property({ type: Object }) card!: Card
  @property({ type: Boolean, reflect: true }) selected = false

  private _open(): void {
    this.dispatchEvent(
      new CustomEvent('card-open', {
        detail: { cardId: this.card.ID },
        bubbles: true,
        composed: true,
      }),
    )
  }

  private _onKeydown(e: KeyboardEvent): void {
    if (e.key === 'Enter' || e.key === ' ') {
      e.preventDefault()
      this._open()
    }
  }

  private _onDragStart(e: DragEvent): void {
    e.dataTransfer?.setData('text/plain', this.card.ID)
    if (e.dataTransfer) e.dataTransfer.effectAllowed = 'move'
  }

  render(): TemplateResult {
    const c = this.card
    return html`
      <div
        class="bcard ${priorityClass(c.Priority)}"
        tabindex="0"
        draggable="true"
        @click=${() => this._open()}
        @keydown=${(e: KeyboardEvent) => this._onKeydown(e)}
        @dragstart=${(e: DragEvent) => this._onDragStart(e)}
      >
        <div class="cid">${c.ID}</div>
        <div class="ct">${c.Title}</div>
        <div class="cf">
          ${c.Agent
            ? html`<span class="av">${initials(c.Agent)}</span>${c.Agent}`
            : c.EpicID
              ? html`${c.EpicID}`
              : ''}
        </div>
      </div>
    `
  }
}

declare global {
  interface HTMLElementTagNameMap { 'kb-board-card': KbBoardCard }
}
