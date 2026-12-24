import { LitElement, html, css, type TemplateResult } from 'lit'
import { customElement, property } from 'lit/decorators.js'
import { sharedStyles } from '../styles/shared'
import type { TaskContract, CardTaskStatus } from '../api/cardtasks'

/** Status → gate-status color class, reusing `.g-pass`/`.g-run` from shared.ts. */
function statusClass(status: CardTaskStatus): string {
  if (status === 'validated' || status === 'integrated') return 'g-pass'
  if (status === 'doing') return 'g-run'
  return ''
}

/**
 * Full DDD contract of a card-task. Dumb/presentational: renders the mockup
 * `.tcontract` — header (id/unit-type/status) + labeled fields, only those
 * with content. Ported from §1.8 of the decomposition spec.
 */
@customElement('kb-task-contract')
export class KbTaskContract extends LitElement {
  static styles = [
    sharedStyles,
    css`
      :host {
        display: block;
      }

      .tcontract {
        margin-top: var(--sp-4);
        border: 1px solid var(--border);
        border-left: 2px solid var(--accent);
        border-radius: var(--radius-md);
        background: var(--bg-base);
        padding: var(--sp-4);
      }
      .tc-h {
        display: flex;
        align-items: center;
        gap: var(--sp-3);
        margin-bottom: var(--sp-3);
      }
      .tc-h .tc-id {
        font-family: var(--font-mono);
        font-size: 12px;
        color: var(--text-primary);
        font-weight: 500;
      }
      .tc-h .utype {
        font-family: var(--font-mono);
        font-size: 8px;
        letter-spacing: 0.06em;
        text-transform: uppercase;
        padding: 0 4px;
        border-radius: 3px;
        border: 1px solid var(--border);
        color: var(--text-secondary);
      }
      .tc-h .utype.aggregate {
        color: var(--live);
        border-color: color-mix(in srgb, var(--live) 40%, transparent);
      }
      .tc-h .utype.class {
        color: var(--accent);
        border-color: color-mix(in srgb, var(--accent) 40%, transparent);
      }
      .tc-h .utype.interface {
        color: var(--low);
        border-color: color-mix(in srgb, var(--low) 40%, transparent);
      }
      .tc-h .tc-st {
        margin-left: auto;
        font-family: var(--font-mono);
        font-size: 9.5px;
        text-transform: uppercase;
        letter-spacing: 0.06em;
      }
      .tc-field {
        margin-bottom: var(--sp-3);
      }
      .tc-field .fk {
        font-family: var(--font-mono);
        font-size: 9px;
        letter-spacing: 0.12em;
        text-transform: uppercase;
        color: var(--text-muted);
        margin-bottom: var(--sp-1);
      }
      .tc-field .fv {
        font-family: var(--font-mono);
        font-size: 11px;
        color: var(--text-secondary);
        line-height: 1.55;
      }
      .tc-field ul {
        list-style: none;
        display: flex;
        flex-direction: column;
        gap: 2px;
      }
      .tc-field li {
        font-family: var(--font-mono);
        font-size: 11px;
        color: var(--text-secondary);
        padding-left: 14px;
        position: relative;
      }
      .tc-field li::before {
        content: '›';
        position: absolute;
        left: 0;
        color: var(--accent);
      }
      .tok {
        display: inline-block;
        font-family: var(--font-mono);
        font-size: 10px;
        color: var(--accent);
        background: var(--accent-glow);
        border-radius: 3px;
        padding: 1px 6px;
        margin: 0 4px 4px 0;
      }
    `,
  ]

  @property({ type: Object, attribute: false }) contract: TaskContract | null = null

  private _text(label: string, value: string | undefined): TemplateResult | string {
    if (!value) return ''
    return html`
      <div class="tc-field">
        <div class="fk">${label}</div>
        <div class="fv">${value}</div>
      </div>
    `
  }

  private _list(label: string, values: string[] | undefined): TemplateResult | string {
    if (!values?.length) return ''
    return html`
      <div class="tc-field">
        <div class="fk">${label}</div>
        <ul>
          ${values.map(v => html`<li>${v}</li>`)}
        </ul>
      </div>
    `
  }

  private _tools(values: string[] | undefined): TemplateResult | string {
    if (!values?.length) return ''
    return html`
      <div class="tc-field">
        <div class="fk">Allowed tools (minimum subset)</div>
        ${values.map(t => html`<span class="tok">${t}</span>`)}
      </div>
    `
  }

  render(): TemplateResult {
    const c = this.contract
    if (!c) {
      return html`<div class="kb-empty">
        Click a card-task to inspect the full contract (Unit, pre/post, AC, deps, allowed_tools).
      </div>`
    }
    return html`
      <div class="tcontract">
        <div class="tc-h">
          <span class="tc-id">${c.taskId}</span>
          <span class="utype ${c.unit.type}">${c.unit.type}</span>
          <span class="tc-st ${statusClass(c.status)}">${c.status}</span>
        </div>
        ${this._text('Unit · module (DDD)', c.unit.name)}
        ${this._text('Card summary (sole teammate context)', c.cardSummary)}
        ${this._list('Preconditions', c.preconditions)}
        ${this._list('Acceptance criteria (given/when/then)', c.acceptanceCriteria)}
        ${this._list('Postconditions', c.postconditions)}
        ${this._list('Invariants ref', c.invariantsRef)}
        ${c.dependencies?.length ? this._text('Dependencies', c.dependencies.join(' · ')) : ''}
        ${this._tools(c.allowedTools)}
        ${this._text('Worktree', c.worktree)}
        ${this._text('Validation report', c.validationReport)}
      </div>
    `
  }
}

declare global {
  interface HTMLElementTagNameMap {
    'kb-task-contract': KbTaskContract
  }
}
