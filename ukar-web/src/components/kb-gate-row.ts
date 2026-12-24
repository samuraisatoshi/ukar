import { LitElement, html, css, type TemplateResult } from 'lit'
import { customElement, property } from 'lit/decorators.js'
import { sharedStyles } from '../styles/shared'

export type GateStatus = 'pass' | 'running' | 'blocked'

const DOT_CLASS: Record<GateStatus, string> = {
  pass: 'on',
  running: 'warn',
  blocked: 'crit',
}

const STATUS_CLASS: Record<GateStatus, string> = {
  pass: 'g-pass',
  running: 'g-run',
  blocked: 'g-block',
}

/**
 * Single governance gate row, faithful to the mockup `.gate`: status dot +
 * name + right-aligned status label (`pass`/`running`/`blocked`).
 */
@customElement('kb-gate-row')
export class KbGateRow extends LitElement {
  static styles = [
    sharedStyles,
    css`
      :host { display: block; }
    `,
  ]

  @property({ type: String }) name = ''
  @property({ type: String }) status: GateStatus = 'pass'

  render(): TemplateResult {
    return html`
      <div class="gate">
        <span class="dot ${DOT_CLASS[this.status]}"></span>
        <span class="g-name">${this.name}</span>
        <span class="g-st ${STATUS_CLASS[this.status]}">${this.status}</span>
      </div>
    `
  }
}

declare global {
  interface HTMLElementTagNameMap { 'kb-gate-row': KbGateRow }
}
