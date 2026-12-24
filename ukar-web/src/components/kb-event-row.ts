import { LitElement, html, css, type TemplateResult } from 'lit'
import { customElement, property } from 'lit/decorators.js'
import { sharedStyles } from '../styles/shared'

export type EventTagVariant = 'a2a' | 'card' | 'deploy' | 'gov'

/**
 * Single activity/preflight event row, faithful to the mockup `.ev`: time,
 * tag chip, message and a trailing right-hand value. The author (optional) is
 * emphasized; author and text are SEPARATE, auto-escaped bindings — never a
 * pre-built HTML string — so untrusted A2A content cannot inject markup
 * (no unsafeHTML in this path; CD-WEB-A2A-FEED-XSS).
 */
@customElement('kb-event-row')
export class KbEventRow extends LitElement {
  static styles = [
    sharedStyles,
    css`
      :host { display: block; }

      /* .ev itself comes from sharedStyles; its :last-child rule can't cross
         the shadow boundary between sibling kb-event-row instances, so the
         border-removal on the true last row is re-applied via :host. */
      :host(:last-child) .ev { border-bottom: 0; }
    `,
  ]

  @property({ type: String }) time = ''
  @property({ type: String, attribute: 'tag-label' }) tagLabel = ''
  @property({ type: String, attribute: 'tag-variant' }) tagVariant: EventTagVariant = 'a2a'
  @property({ type: String }) author?: string
  @property({ type: String }) text = ''
  @property({ type: String }) trailing?: string

  render(): TemplateResult {
    return html`
      <div class="ev">
        <span class="t">${this.time}</span>
        <span class="tag ${this.tagVariant}">${this.tagLabel}</span>
        <span class="msg">${this.author ? html`<b>${this.author}</b> ` : ''}${this.text}</span>
        <span class="t">${this.trailing ?? ''}</span>
      </div>
    `
  }
}

declare global {
  interface HTMLElementTagNameMap { 'kb-event-row': KbEventRow }
}
