import { LitElement, html, css, type TemplateResult } from 'lit'
import { customElement, property } from 'lit/decorators.js'
import { sharedStyles } from '../styles/shared'

/**
 * Single stat card, faithful to the mockup `.stat`: label, big value (with
 * optional unit), optional meta line and optional progress bar. `value`
 * of "—" is a valid empty state (no fabricated data).
 */
@customElement('kb-stat-tile')
export class KbStatTile extends LitElement {
  static styles = [
    sharedStyles,
    css`
      :host { display: block; }
    `,
  ]

  @property({ type: String }) label = ''
  @property({ type: String }) value = '—'
  @property({ type: String }) unit?: string
  @property({ type: String }) meta?: string
  @property({ type: Number, attribute: 'bar-percent' }) barPercent?: number

  render(): TemplateResult {
    return html`
      <div class="stat">
        <div class="k">${this.label}</div>
        <div class="v">${this.value}${this.unit ? html`<small>${this.unit}</small>` : ''}</div>
        ${this.meta ? html`<div class="m">${this.meta}</div>` : ''}
        ${this.barPercent != null
          ? html`<div class="bar"><i style="width:${this.barPercent}%"></i></div>`
          : ''}
      </div>
    `
  }
}

declare global {
  interface HTMLElementTagNameMap { 'kb-stat-tile': KbStatTile }
}
