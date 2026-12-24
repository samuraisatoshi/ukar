import { LitElement, html, css, type TemplateResult } from 'lit'
import { customElement } from 'lit/decorators.js'
import '../components/kb-epic-tree'

@customElement('view-epics')
export class ViewEpics extends LitElement {
  static styles = css`
    :host { display: block; height: 100%; overflow-y: auto; }
  `
  render(): TemplateResult {
    return html`<kb-epic-tree></kb-epic-tree>`
  }
}

declare global {
  interface HTMLElementTagNameMap { 'view-epics': ViewEpics }
}
