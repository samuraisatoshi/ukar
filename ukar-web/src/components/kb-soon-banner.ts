import { LitElement, html, css, type TemplateResult } from 'lit'
import { customElement, property } from 'lit/decorators.js'
import { sharedStyles } from '../styles/shared'

/**
 * Mini section header hosting a "próxima onda" badge, faithful to the
 * mockup's inline reuse of `.topbar` (`height:auto;border:0;background:none;
 * padding:0`) purely to host `.soon-tag`. Used in Deploy/Health above their
 * grids — not to be confused with the global `kb-topbar`.
 */
@customElement('kb-soon-banner')
export class KbSoonBanner extends LitElement {
  static styles = [
    sharedStyles,
    css`
      :host { display: block; }

      /* .soon-tag comes from sharedStyles; .banner (the inline .topbar
         reset used purely to host it) is local to this component. */
      .banner {
        height: auto;
        border: 0;
        background: none;
        padding: 0;
        display: flex;
        align-items: center;
      }
    `,
  ]

  @property({ type: String }) label = ''

  render(): TemplateResult {
    return html`
      <div class="banner">
        <span class="soon-tag">${this.label}</span>
      </div>
    `
  }
}

declare global {
  interface HTMLElementTagNameMap { 'kb-soon-banner': KbSoonBanner }
}
