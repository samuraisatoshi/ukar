import { LitElement, html, css, type TemplateResult } from 'lit'
import { customElement, property } from 'lit/decorators.js'
import { sharedStyles } from '../styles/shared'

/**
 * Universal block container, faithful to the mockup `.panel`/`.panel-h`: a
 * header row (title + either a live/SSE badge or a static count) and a
 * `<slot>` for the body. Used across Mission Control, Sprints, Epics,
 * Roadmap, Workspaces, Agents and Deploy to avoid repeating the wrapper
 * markup in every view.
 */
@customElement('kb-panel')
export class KbPanel extends LitElement {
  static styles = [
    sharedStyles,
    css`
      :host { display: block; }
    `,
  ]

  @property({ type: String }) heading = ''
  @property({ type: String }) count?: string
  @property({ type: Boolean }) live = false

  render(): TemplateResult {
    return html`
      <div class="panel">
        <div class="panel-h">
          <h2>${this.heading}</h2>
          ${this.live
            ? html`<span class="rt"><span class="dot live"></span>ao vivo · SSE</span>`
            : this.count
              ? html`<span class="count">${this.count}</span>`
              : ''}
        </div>
        <slot></slot>
      </div>
    `
  }
}

declare global {
  interface HTMLElementTagNameMap { 'kb-panel': KbPanel }
}
