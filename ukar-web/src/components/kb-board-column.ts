import { LitElement, html, css, type TemplateResult } from 'lit'
import { customElement, property, state } from 'lit/decorators.js'
import { sharedStyles } from '../styles/shared'
import type { Card } from '../api/types'
import './kb-board-card'

/**
 * Board column, dumb/presentational: renders the mockup `.bcol` — a mono
 * uppercase header with the column label + card count pill, and a body of
 * `kb-board-card`s. `card-open` bubbles up from the cards untouched.
 * Owns its own drag-over/inline-create UI state but emits `card-drop`
 * (CD-WEB-026) and `card-create-request` for the smart container to act on —
 * it never calls the API itself.
 */
@customElement('kb-board-column')
export class KbBoardColumn extends LitElement {
  static styles = [
    sharedStyles,
    css`
      :host { display: block; }

      .bcol {
        flex: 0 0 210px;
        background: var(--bg-surface);
        border: 1px solid var(--border);
        border-radius: var(--radius-lg);
        display: flex;
        flex-direction: column;
        max-height: 72vh;
        transition: var(--transition);
      }
      .bcol.dragover {
        border-color: var(--accent);
        box-shadow: var(--shadow-accent);
      }
      .bcol-h {
        display: flex;
        justify-content: space-between;
        align-items: center;
        padding: var(--sp-3) var(--sp-4);
        border-bottom: 1px solid var(--border-dim);
        font-family: var(--font-mono);
        font-size: 10.5px;
        letter-spacing: 0.1em;
        text-transform: uppercase;
        color: var(--text-secondary);
      }
      .bcol-h-r {
        display: flex;
        align-items: center;
        gap: var(--sp-2);
      }
      .bcol-h .n {
        background: var(--bg-raised);
        color: var(--text-muted);
        border-radius: 20px;
        padding: 0 7px;
        font-size: 10px;
      }
      .bcol-add {
        background: transparent;
        border: none;
        color: var(--text-secondary);
        cursor: pointer;
        font-family: var(--font-mono);
        font-size: 13px;
        line-height: 1;
        padding: 0;
      }
      .bcol-add:hover { color: var(--accent); }
      .bcol-b {
        padding: var(--sp-3);
        display: flex;
        flex-direction: column;
        gap: var(--sp-2);
        overflow: auto;
      }
      .bcol-new-input {
        width: 100%;
        box-sizing: border-box;
        background: var(--bg-raised);
        border: 1px solid var(--accent);
        border-radius: var(--radius-md);
        color: var(--text-primary);
        font-family: var(--font-mono);
        font-size: 12px;
        padding: var(--sp-2);
      }
    `,
  ]

  @property({ type: String }) label = ''
  @property({ attribute: false }) cards: Card[] = []
  @property({ type: String }) selectedId = ''
  @property({ type: String }) status = ''
  /** Only the column a freshly created card actually lands in offers "+" (CardService.Create always starts in backlog). */
  @property({ type: Boolean }) canCreate = false

  @state() private _dragOver = false
  @state() private _creating = false

  private _onDragOver(e: DragEvent): void {
    e.preventDefault()
    if (e.dataTransfer) e.dataTransfer.dropEffect = 'move'
    this._dragOver = true
  }

  private _onDragLeave(): void {
    this._dragOver = false
  }

  private _onDrop(e: DragEvent): void {
    e.preventDefault()
    this._dragOver = false
    const cardId = e.dataTransfer?.getData('text/plain')
    if (!cardId) return
    this.dispatchEvent(
      new CustomEvent('card-drop', {
        detail: { cardId, to: this.status },
        bubbles: true,
        composed: true,
      }),
    )
  }

  private _submitCreate(input: HTMLInputElement): void {
    const title = input.value.trim()
    if (title) {
      this.dispatchEvent(
        new CustomEvent('card-create-request', {
          detail: { title },
          bubbles: true,
          composed: true,
        }),
      )
    }
    input.value = ''
    this._creating = false
  }

  private _onCreateKeydown(e: KeyboardEvent): void {
    if (e.key === 'Enter') {
      this._submitCreate(e.target as HTMLInputElement)
    } else if (e.key === 'Escape') {
      ;(e.target as HTMLInputElement).value = ''
      this._creating = false
    }
  }

  render(): TemplateResult {
    return html`
      <div
        class="bcol ${this._dragOver ? 'dragover' : ''}"
        @dragover=${(e: DragEvent) => this._onDragOver(e)}
        @dragleave=${() => this._onDragLeave()}
        @drop=${(e: DragEvent) => this._onDrop(e)}
      >
        <div class="bcol-h">
          <span>${this.label}</span>
          <div class="bcol-h-r">
            ${this.canCreate
              ? html`<button class="bcol-add" title="Novo card" @click=${() => (this._creating = !this._creating)}>
                  +
                </button>`
              : ''}
            <span class="n">${this.cards.length}</span>
          </div>
        </div>
        <div class="bcol-b">
          ${this._creating
            ? html`<input
                class="bcol-new-input"
                autofocus
                placeholder="Card title…"
                @keydown=${(e: KeyboardEvent) => this._onCreateKeydown(e)}
                @blur=${(e: FocusEvent) => this._submitCreate(e.target as HTMLInputElement)}
              />`
            : ''}
          ${this.cards.map(
            c => html`<kb-board-card .card=${c} ?selected=${c.ID === this.selectedId}></kb-board-card>`,
          )}
        </div>
      </div>
    `
  }
}

declare global {
  interface HTMLElementTagNameMap { 'kb-board-column': KbBoardColumn }
}
