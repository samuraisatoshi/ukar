import { LitElement, html, css, type TemplateResult } from 'lit'
import { customElement, property } from 'lit/decorators.js'
import { sharedStyles } from '../styles/shared'

export type ListItemPillVariant = 'done' | 'prog' | 'back' | 'appr'

/**
 * Rich list row: a mono header line, a wrapping subtitle (never a narrow
 * fixed-width column — this is what made kb-row-item overflow badly with
 * long titles), a muted detail line, and a trailing status pill. Fires
 * `item-click` (bubbles, composed) so a parent can navigate without this
 * component knowing about routing.
 */
@customElement('kb-list-item')
export class KbListItem extends LitElement {
  static styles = [
    sharedStyles,
    css`
      :host { display: block; }

      .li {
        display: flex;
        align-items: flex-start;
        gap: var(--sp-4);
        padding: var(--sp-3) var(--sp-4);
        border-radius: var(--radius-md);
        cursor: pointer;
        transition: background var(--transition);
      }
      .li:hover { background: var(--bg-hover); }

      .li-main { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 3px; }
      .li-header {
        font-family: var(--font-mono);
        font-size: 11px;
        color: var(--accent);
        overflow: hidden;
        text-overflow: ellipsis;
        white-space: nowrap;
      }
      .li-subtitle {
        font-size: 13px;
        color: var(--text-primary);
        line-height: 1.4;
        overflow-wrap: anywhere;
      }
      .li-detail {
        font-family: var(--font-mono);
        font-size: 10.5px;
        color: var(--text-muted);
      }
      .li-pill { flex-shrink: 0; margin-top: 2px; }
    `,
  ]

  @property({ type: String }) header = ''
  @property({ type: String }) subtitle = ''
  @property({ type: String }) detail?: string
  @property({ type: String, attribute: 'pill-label' }) pillLabel?: string
  @property({ type: String, attribute: 'pill-variant' }) pillVariant?: ListItemPillVariant

  private _onClick(): void {
    this.dispatchEvent(new CustomEvent('item-click', { bubbles: true, composed: true }))
  }

  render(): TemplateResult {
    return html`
      <div class="li" @click=${this._onClick}>
        <div class="li-main">
          <span class="li-header">${this.header}</span>
          <span class="li-subtitle">${this.subtitle}</span>
          ${this.detail ? html`<span class="li-detail">${this.detail}</span>` : ''}
        </div>
        ${this.pillLabel
          ? html`<span class="li-pill pill ${this.pillVariant ?? ''}">${this.pillLabel}</span>`
          : ''}
      </div>
    `
  }
}

declare global {
  interface HTMLElementTagNameMap { 'kb-list-item': KbListItem }
}
