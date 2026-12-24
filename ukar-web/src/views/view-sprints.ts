import { LitElement, html, css, type TemplateResult } from 'lit'
import { customElement } from 'lit/decorators.js'
import '../components/kb-sprint-panel'

@customElement('view-sprints')
export class ViewSprints extends LitElement {
  static styles = css`
    :host { display: block; height: 100%; overflow-y: auto; }
  `
  render(): TemplateResult {
    return html`<kb-sprint-panel></kb-sprint-panel>`
  }
}

declare global {
  interface HTMLElementTagNameMap { 'view-sprints': ViewSprints }
}
