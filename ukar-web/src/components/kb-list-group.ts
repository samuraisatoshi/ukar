import { LitElement, html, css, type TemplateResult } from 'lit'
import { customElement, property, state } from 'lit/decorators.js'
import { sharedStyles } from '../styles/shared'

/**
 * Collapsible section wrapping a `<slot>` of `kb-list-item`s, faithful to the
 * grooming/epic/sprint collapsible-header pattern already used elsewhere
 * (kb-sprint-panel). Starts open by default; click the header to toggle.
 */
@customElement('kb-list-group')
export class KbListGroup extends LitElement {
  static styles = [
    sharedStyles,
    css`
      :host { display: block; }

      .group-h {
        display: flex;
        align-items: center;
        gap: var(--sp-3);
        padding: var(--sp-2) var(--sp-4);
        cursor: pointer;
        user-select: none;
        font-family: var(--font-mono);
        font-size: 10.5px;
        letter-spacing: 0.08em;
        text-transform: uppercase;
        color: var(--text-muted);
      }
      .group-h:hover { color: var(--text-secondary); }
      .group-h .chevron { transition: transform var(--transition); }
      .group-h .chevron.open { transform: rotate(90deg); }
      .group-h .count { margin-left: auto; color: var(--text-secondary); }

      .group-body { display: flex; flex-direction: column; }
      .group-body.closed { display: none; }
    `,
  ]

  @property({ type: String }) label = ''
  @property({ type: Number }) count = 0
  @property({ type: Boolean, attribute: 'open' }) defaultOpen = true

  @state() private _open = true

  connectedCallback(): void {
    super.connectedCallback()
    this._open = this.defaultOpen
  }

  private _toggle(): void {
    this._open = !this._open
  }

  render(): TemplateResult {
    return html`
      <div class="group-h" @click=${this._toggle}>
        <span class="chevron ${this._open ? 'open' : ''}">›</span>
        <span>${this.label}</span>
        <span class="count">${this.count}</span>
      </div>
      <div class="group-body ${this._open ? '' : 'closed'}">
        <slot></slot>
      </div>
    `
  }
}

declare global {
  interface HTMLElementTagNameMap { 'kb-list-group': KbListGroup }
}
