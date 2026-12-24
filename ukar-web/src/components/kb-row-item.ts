import { LitElement, html, css, type TemplateResult } from 'lit'
import { customElement, property } from 'lit/decorators.js'
import { sharedStyles } from '../styles/shared'

export type PillVariant = 'done' | 'prog' | 'back' | 'appr'

/**
 * Single row, faithful to the mockup `.erow`: id, title, optional progress
 * bar (or an empty placeholder cell when absent, e.g. Sprints) and an
 * optional status pill. Reused by Sprints/Epics/Roadmap row lists.
 */
@customElement('kb-row-item')
export class KbRowItem extends LitElement {
  static styles = [
    sharedStyles,
    css`
      :host { display: block; }

      /* .erow itself comes from sharedStyles; its :last-child rule can't
         cross the shadow boundary between sibling kb-row-item instances, so
         the border-removal on the true last row is re-applied via :host. */
      :host(:last-child) .erow { border-bottom: 0; }
    `,
  ]

  @property({ type: String, attribute: 'item-id' }) itemId = ''
  @property({ type: String }) title = ''
  @property({ type: Number }) progress?: number
  @property({ type: String, attribute: 'pill-label' }) pillLabel?: string
  @property({ type: String, attribute: 'pill-variant' }) pillVariant?: PillVariant

  render(): TemplateResult {
    return html`
      <div class="erow">
        <span class="eid">${this.itemId}</span>
        <span class="etitle">${this.title}</span>
        ${this.progress != null
          ? html`<span class="eprog"><span class="bar"><i style="width:${this.progress}%"></i></span></span>`
          : html`<span></span>`}
        ${this.pillLabel
          ? html`<span class="pill ${this.pillVariant ?? ''}">${this.pillLabel}</span>`
          : ''}
      </div>
    `
  }
}

declare global {
  interface HTMLElementTagNameMap { 'kb-row-item': KbRowItem }
}
