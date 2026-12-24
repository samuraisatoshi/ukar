import { LitElement, html, css, type TemplateResult } from 'lit'
import { customElement } from 'lit/decorators.js'
import { sharedStyles } from '../styles/shared'

/**
 * Column wrapper for `kb-row-item`s, faithful to the mockup `.rows`.
 * Normally lives inside a `kb-panel`. No props — purely structural.
 */
@customElement('kb-row-list')
export class KbRowList extends LitElement {
  static styles = [
    sharedStyles,
    css`
      :host { display: block; }
    `,
  ]

  render(): TemplateResult {
    return html`
      <div class="rows">
        <slot></slot>
      </div>
    `
  }
}

declare global {
  interface HTMLElementTagNameMap { 'kb-row-list': KbRowList }
}
