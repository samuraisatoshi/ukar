import { LitElement, html, css, type TemplateResult } from 'lit'
import { customElement } from 'lit/decorators.js'
import '../components/kb-explorer'

@customElement('view-explorer')
export class ViewExplorer extends LitElement {
  static styles = css`
    :host { display: block; height: 100%; }
  `
  render(): TemplateResult {
    return html`<kb-explorer></kb-explorer>`
  }
}

declare global {
  interface HTMLElementTagNameMap { 'view-explorer': ViewExplorer }
}
