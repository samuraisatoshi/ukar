import { LitElement, html, css, type TemplateResult } from 'lit'
import { customElement, property } from 'lit/decorators.js'
import { sharedStyles } from '../styles/shared'
import type { GateStatus } from './kb-gate-row'
import './kb-gate-row'

export interface GateItem {
  name: string
  status: GateStatus
}

/**
 * Vertical list of `kb-gate-row`s, faithful to the mockup `.gates`. Reused
 * by Mission Control (summary gates) and Deploy (full pipeline) — same
 * component, different quantity/filter via the `gates` prop.
 */
@customElement('kb-gate-list')
export class KbGateList extends LitElement {
  static styles = [
    sharedStyles,
    css`
      :host { display: block; }
    `,
  ]

  @property({ type: Array }) gates: GateItem[] = []

  render(): TemplateResult {
    if (!this.gates.length) {
      return html`<div class="gates"><div class="kb-empty">No gates.</div></div>`
    }
    return html`
      <div class="gates">
        ${this.gates.map((g) => html`<kb-gate-row .name=${g.name} .status=${g.status}></kb-gate-row>`)}
      </div>
    `
  }
}

declare global {
  interface HTMLElementTagNameMap { 'kb-gate-list': KbGateList }
}
