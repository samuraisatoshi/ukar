import { LitElement, html, css, type TemplateResult } from 'lit'
import { customElement, property, state } from 'lit/decorators.js'
import { sharedStyles } from '../styles/shared'
import type { EventTagVariant } from './kb-event-row'
import './kb-event-row'

export interface EventItem {
  time: string
  tagLabel: string
  tagVariant: EventTagVariant | string
  author?: string
  text: string
  trailing?: string
}

/**
 * Vertical feed of `kb-event-row`s, faithful to the mockup `.feed`. Reused
 * by Mission Control (Atividade, SSE) and Deploy (Preflight). Paginates at
 * `pageSize` (default 10) instead of rendering unboundedly — a live feed can
 * otherwise grow tall enough to stretch its whole grid row.
 */
@customElement('kb-event-feed')
export class KbEventFeed extends LitElement {
  static styles = [
    sharedStyles,
    css`
      :host { display: block; }

      .pager {
        display: flex;
        align-items: center;
        justify-content: space-between;
        padding: var(--sp-2) var(--sp-4);
        border-top: 1px solid var(--border-dim);
        font-family: var(--font-mono);
        font-size: 10.5px;
        color: var(--text-muted);
      }
      .pager button {
        background: none;
        border: 1px solid var(--border);
        border-radius: var(--radius-sm);
        color: var(--text-secondary);
        font-family: var(--font-mono);
        font-size: 10.5px;
        padding: 2px 8px;
        cursor: pointer;
      }
      .pager button:hover:not(:disabled) { background: var(--bg-hover); }
      .pager button:disabled { opacity: 0.4; cursor: default; }
    `,
  ]

  @property({ type: Array }) events: EventItem[] = []
  @property({ type: Number, attribute: 'page-size' }) pageSize = 10

  @state() private _page = 0

  private get _pageCount(): number {
    return Math.max(1, Math.ceil(this.events.length / this.pageSize))
  }

  render(): TemplateResult {
    if (!this.events.length) {
      return html`<div class="feed"><div class="kb-empty">No recent activity.</div></div>`
    }
    const page = Math.min(this._page, this._pageCount - 1)
    const start = page * this.pageSize
    const pageEvents = this.events.slice(start, start + this.pageSize)
    return html`
      <div class="feed">
        ${pageEvents.map(
          (e) => html`
            <kb-event-row
              .time=${e.time}
              .tagLabel=${e.tagLabel}
              .tagVariant=${e.tagVariant}
              .author=${e.author}
              .text=${e.text}
              .trailing=${e.trailing}
            ></kb-event-row>
          `,
        )}
      </div>
      ${this.events.length > this.pageSize
        ? html`
            <div class="pager">
              <span>${start + 1}–${start + pageEvents.length} of ${this.events.length}</span>
              <span>
                <button ?disabled=${page === 0} @click=${() => (this._page = page - 1)}>‹ previous</button>
                <button ?disabled=${page >= this._pageCount - 1} @click=${() => (this._page = page + 1)}>next ›</button>
              </span>
            </div>
          `
        : ''}
    `
  }
}

declare global {
  interface HTMLElementTagNameMap { 'kb-event-feed': KbEventFeed }
}
