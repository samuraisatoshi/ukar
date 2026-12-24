import { LitElement, html, css, type TemplateResult } from 'lit'
import { customElement, property } from 'lit/decorators.js'
import { sharedStyles } from '../styles/shared'
import type { CardTaskSummary, CardTaskStatus } from '../api/cardtasks'

/** Last path/dot segment of a unit name, e.g. `internal/app/foo.Bar` → `Bar`. */
function lastSegment(name: string): string {
  const bySlash = name.split('/')
  if (bySlash.length > 1) return bySlash[bySlash.length - 1]
  const byDot = name.split('.')
  return byDot[byDot.length - 1]
}

/** Status → `.stcard` left-stripe class (`done`/`wip`/none), mirroring the mockup. */
function stripeClass(status: CardTaskStatus): string {
  if (status === 'validated' || status === 'integrated') return 'done'
  if (status === 'doing') return 'wip'
  return ''
}

/**
 * Single card-task chip in the sub-board. Dumb/presentational: renders the
 * mockup `.stcard` — task id, optional unit-type badge, truncated unit name —
 * and emits `task-select` on click. Ported from §1.7 of the decomposition spec.
 */
@customElement('kb-task-card')
export class KbTaskCard extends LitElement {
  static styles = [
    sharedStyles,
    css`
      :host {
        display: block;
      }

      .stcard {
        background: var(--bg-raised);
        border: 1px solid var(--border-dim);
        border-left: 2px solid var(--accent-dim);
        border-radius: var(--radius-sm);
        padding: var(--sp-2);
        margin-bottom: var(--sp-2);
        cursor: pointer;
        transition: var(--transition);
      }
      .stcard:hover {
        border-color: var(--accent);
      }
      :host([selected]) .stcard {
        border-color: var(--accent);
        box-shadow: var(--shadow-accent);
      }
      .stcard .tid {
        font-family: var(--font-mono);
        font-size: 9px;
        color: var(--text-muted);
      }
      .stcard .utype {
        font-family: var(--font-mono);
        font-size: 8px;
        letter-spacing: 0.06em;
        text-transform: uppercase;
        padding: 0 4px;
        border-radius: 3px;
        border: 1px solid var(--border);
        color: var(--text-secondary);
      }
      .stcard .utype.aggregate {
        color: var(--live);
        border-color: color-mix(in srgb, var(--live) 40%, transparent);
      }
      .stcard .utype.class {
        color: var(--accent);
        border-color: color-mix(in srgb, var(--accent) 40%, transparent);
      }
      .stcard .utype.interface {
        color: var(--low);
        border-color: color-mix(in srgb, var(--low) 40%, transparent);
      }
      .stcard .uname {
        display: block;
        color: var(--text-primary);
        font-size: 10px;
        font-family: var(--font-mono);
        margin-top: 3px;
        word-break: break-all;
        line-height: 1.3;
      }
      .stcard.done {
        border-left-color: var(--good);
      }
      .stcard.wip {
        border-left-color: var(--live);
      }
    `,
  ]

  @property({ type: Object, attribute: false }) task!: CardTaskSummary
  @property({ type: Boolean, reflect: true }) selected = false

  private _select(): void {
    this.dispatchEvent(
      new CustomEvent('task-select', {
        detail: { taskId: this.task.id },
        bubbles: true,
        composed: true,
      }),
    )
  }

  render(): TemplateResult {
    const t = this.task
    return html`
      <div class="stcard ${stripeClass(t.status)}" @click=${() => this._select()}>
        <div class="tid">${t.id}</div>
        ${t.unitType ? html`<span class="utype ${t.unitType}">${t.unitType}</span>` : ''}
        <span class="uname">${lastSegment(t.unitName)}</span>
      </div>
    `
  }
}

declare global {
  interface HTMLElementTagNameMap {
    'kb-task-card': KbTaskCard
  }
}
