import { LitElement, html, css, type TemplateResult } from 'lit'
import { customElement, property } from 'lit/decorators.js'
import { sharedStyles } from '../styles/shared'

/**
 * Grid wrapper for `kb-stat-tile`s, faithful to the mockup `.stats`. Column
 * count is a prop (not hardcoded) since the mockup overrides it inline per
 * view (5 in Mission Control, 4 in Sprints).
 */
@customElement('kb-stats-row')
export class KbStatsRow extends LitElement {
  static styles = [
    sharedStyles,
    css`
      :host { display: block; }
    `,
  ]

  @property({ type: Number }) columns = 5

  render(): TemplateResult {
    return html`
      <div class="stats" style="grid-template-columns:repeat(${this.columns},1fr)">
        <slot></slot>
      </div>
    `
  }
}

declare global {
  interface HTMLElementTagNameMap { 'kb-stats-row': KbStatsRow }
}
