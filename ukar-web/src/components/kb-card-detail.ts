import { LitElement, html, css, type TemplateResult } from 'lit'
import { customElement, property } from 'lit/decorators.js'
import { sharedStyles } from '../styles/shared'
import type { Card } from '../api/types'
import type { GateMeta, GitStateView, TokenInfo, ScopeDoc } from './board-types'
import type { CardTaskSummary, TaskContract } from '../api/cardtasks'
import './kb-acceptance-criteria'
import './kb-card-meta'
import './kb-scope-doc'
import './kb-task-subboard'
import './kb-task-contract'

/** Status → `.pill` variant, mirroring the mockup's status-color mapping. */
function statusPillClass(status: string): string {
  if (status === 'done' || status === 'tested') return 'done'
  if (status === 'backlog' || status === 'ready' || status === 'grooming') return 'back'
  return 'prog'
}

/**
 * Inline card-detail panel (not a modal/drawer): sits below the board and
 * pushes page scroll, per the approved mockup. Dumb component: props in,
 * events out, no fetch. Ported from mockup `.detail`/`.dp-*` (§1.6/§4/§5 of
 * the decomposition spec).
 */
@customElement('kb-card-detail')
export class KbCardDetail extends LitElement {
  static styles = [
    sharedStyles,
    css`
      :host {
        display: block;
      }

      .detail {
        margin-top: var(--sp-6);
        border: 1px solid var(--border);
        border-top: 2px solid var(--accent);
        border-radius: var(--radius-lg);
        background: var(--bg-surface);
        overflow: hidden;
      }
      .dp-head {
        display: flex;
        align-items: flex-start;
        gap: var(--sp-3);
        padding: var(--sp-5);
        border-bottom: 1px solid var(--border-dim);
      }
      .dp-head .dp-id {
        font-family: var(--font-mono);
        font-size: 11px;
        color: var(--text-muted);
      }
      .dp-head h3 {
        font-family: var(--font-display);
        font-size: 16px;
        font-weight: 600;
        margin-top: 2px;
        text-wrap: balance;
      }
      .dp-head .dp-meta {
        display: flex;
        gap: var(--sp-2);
        margin-top: var(--sp-3);
        flex-wrap: wrap;
      }
      .dp-close {
        margin-left: auto;
        background: var(--bg-raised);
        border: 1px solid var(--border);
        color: var(--text-secondary);
        border-radius: var(--radius-sm);
        width: 28px;
        height: 28px;
        cursor: pointer;
        font-size: 16px;
        flex: 0 0 auto;
      }
      .dp-close:hover {
        color: var(--text-primary);
        border-color: var(--accent);
      }
      .dp-body {
        display: grid;
        grid-template-columns: 1fr 1.4fr;
        gap: 0;
      }
      .dp-col {
        padding: var(--sp-5);
      }
      .dp-col + .dp-col {
        border-left: 1px solid var(--border-dim);
      }
      .dp-lbl {
        font-family: var(--font-mono);
        font-size: 10px;
        letter-spacing: 0.13em;
        text-transform: uppercase;
        color: var(--text-muted);
        margin-bottom: var(--sp-3);
      }
      @media (max-width: 960px) {
        .dp-body {
          grid-template-columns: 1fr;
        }
        .dp-col + .dp-col {
          border-left: 0;
          border-top: 1px solid var(--border-dim);
        }
      }
    `,
  ]

  @property({ type: Object, attribute: false }) card: Card | null = null
  @property({ type: Array, attribute: false }) tasks: CardTaskSummary[] = []
  @property({ type: Object, attribute: false }) contract: TaskContract | null = null
  @property({ type: String }) selectedTaskId = ''
  @property({ type: Array, attribute: false }) gates: GateMeta[] = []
  @property({ type: Object, attribute: false }) gitState: GitStateView | null = null
  @property({ type: Object, attribute: false }) tokens: TokenInfo | null = null
  @property({ type: Object, attribute: false }) scope: ScopeDoc | null = null

  private _onClose(): void {
    this.dispatchEvent(new CustomEvent('detail-close', { bubbles: true, composed: true }))
  }

  render(): TemplateResult {
    if (!this.card) return html``
    const c = this.card
    return html`
      <div class="detail">
        <div class="dp-head">
          <div>
            <div class="dp-id">${c.ID}</div>
            <h3>${c.Title}</h3>
            <div class="dp-meta">
              <span class="pill ${statusPillClass(c.Status)}">${c.Status}</span>
              <span class="pill back">prio ${c.Priority}</span>
              <span class="pill back">@ ${c.Agent || '—'}</span>
            </div>
          </div>
          <button class="dp-close" @click=${() => this._onClose()}>×</button>
        </div>
        <div class="dp-body">
          <div class="dp-col">
            <div class="dp-lbl">Acceptance criteria (Card)</div>
            <kb-acceptance-criteria .criteria=${c.Criteria}></kb-acceptance-criteria>

            <div class="dp-lbl" style="margin-top:var(--sp-5)">Scope doc</div>
            <kb-scope-doc .scope=${this.scope}></kb-scope-doc>

            <div class="dp-lbl" style="margin-top:var(--sp-5)">Card</div>
            <kb-card-meta
              .epic=${c.EpicID}
              .sprint=${c.SprintID}
              .dependsOn=${c.DependsOn}
              .gitState=${this.gitState}
              .gates=${this.gates}
              .tokens=${this.tokens}
            ></kb-card-meta>
          </div>
          <div class="dp-col">
            <div class="dp-lbl">Card-tasks · sub-board (draft → ready → doing → validated → integrated)</div>
            <kb-task-subboard .tasks=${this.tasks} .selectedTaskId=${this.selectedTaskId}></kb-task-subboard>
            <kb-task-contract .contract=${this.contract}></kb-task-contract>
          </div>
        </div>
      </div>
    `
  }
}

declare global {
  interface HTMLElementTagNameMap {
    'kb-card-detail': KbCardDetail
  }
}
