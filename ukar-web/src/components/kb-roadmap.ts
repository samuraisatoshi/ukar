import { LitElement, html, css, type TemplateResult } from 'lit'
import { customElement, state } from 'lit/decorators.js'
import { RoadmapAPI, EpicAPI, type RoadmapRelease, type RoadmapItem, type Epic } from '../api/index'
import { navigate } from '../router'

const ITEM_STATUS_COLOR: Record<string, string> = {
  planned:   'var(--text-muted)',
  active:    'var(--accent)',
  completed: 'var(--low)',
  cancelled: 'var(--high)',
}

@customElement('kb-roadmap')
export class KbRoadmap extends LitElement {
  static styles = css`
    :host { display: flex; flex-direction: column; gap: var(--sp-5); }

    .loading { color: var(--text-muted); font-family: var(--font-mono); font-size: 12px; padding: var(--sp-4); }

    .error-banner {
      background: rgba(248,113,113,.1); border: 1px solid rgba(248,113,113,.3);
      border-radius: var(--radius-md); padding: var(--sp-3) var(--sp-4);
      color: var(--high); font-size: 13px;
    }

    /* Horizontal swimlane layout */
    .roadmap-grid {
      display: grid;
      grid-template-columns: repeat(auto-fill, minmax(280px, 1fr));
      gap: var(--sp-4);
    }

    @media (max-width: 640px) {
      .roadmap-grid { grid-template-columns: 1fr; }
    }

    .release-lane {
      background: var(--bg-surface);
      border: 1px solid var(--border);
      border-radius: var(--radius-lg);
      overflow: hidden;
      display: flex;
      flex-direction: column;
    }

    .release-header {
      padding: var(--sp-4) var(--sp-5) var(--sp-3);
      border-bottom: 1px solid var(--border);
      background: var(--bg-raised);
    }

    .release-tag {
      display: inline-block;
      font-family: var(--font-mono);
      font-size: 10px;
      color: var(--accent);
      background: var(--accent-glow);
      border: 1px solid rgba(6,182,212,.25);
      border-radius: 3px;
      padding: 2px 7px;
      margin-bottom: var(--sp-2);
    }

    .release-title {
      font-family: var(--font-display);
      font-size: 15px;
      font-weight: 700;
      color: var(--text-primary);
      margin-bottom: var(--sp-1);
    }

    .release-date {
      font-family: var(--font-mono);
      font-size: 11px;
      color: var(--text-muted);
      margin-bottom: var(--sp-3);
    }

    .progress-bar-wrap { margin-bottom: var(--sp-1); }
    .progress-meta {
      display: flex; justify-content: space-between; align-items: center;
      margin-bottom: var(--sp-1);
    }
    .progress-label { font-size: 10px; font-family: var(--font-mono); color: var(--text-muted); }
    .progress-track { height: 4px; background: var(--border); border-radius: 2px; overflow: hidden; }
    .progress-fill  { height: 100%; background: var(--accent); border-radius: 2px; transition: width .4s ease; }

    .release-body {
      padding: var(--sp-3) var(--sp-5) var(--sp-4);
      flex: 1;
      display: flex;
      flex-direction: column;
      gap: var(--sp-4);
    }

    /* Epics section */
    .section-label {
      font-size: 10px; font-weight: 600; text-transform: uppercase; letter-spacing: .08em;
      color: var(--text-muted); margin-bottom: var(--sp-2);
    }

    .epics-list { display: flex; flex-wrap: wrap; gap: var(--sp-2); }

    .epic-badge {
      display: inline-flex; align-items: center; gap: var(--sp-1);
      font-size: 11px; font-family: var(--font-mono);
      padding: 3px 8px; border-radius: 4px;
      cursor: pointer;
      border: 1px solid transparent;
      transition: border-color var(--transition), background var(--transition);
    }
    .epic-badge:hover { border-color: var(--accent); background: var(--accent-glow); }

    .epic-dot { width: 6px; height: 6px; border-radius: 50%; }

    /* Items section */
    .items-list { display: flex; flex-direction: column; gap: var(--sp-2); }

    .item-row {
      display: flex; align-items: flex-start; gap: var(--sp-3);
      padding: var(--sp-2) var(--sp-3);
      border-radius: var(--radius-sm);
      background: var(--bg-raised);
      border: 1px solid var(--border-dim);
      transition: border-color var(--transition);
    }
    .item-row:hover { border-color: var(--border); }

    .item-dot { width: 8px; height: 8px; border-radius: 50%; flex-shrink: 0; margin-top: 4px; }
    .item-title { font-size: 12px; color: var(--text-primary); flex: 1; line-height: 1.4; }
    .item-status {
      font-size: 10px; font-family: var(--font-mono);
      padding: 1px 5px; border-radius: 3px;
      flex-shrink: 0;
      background: var(--bg-surface); color: var(--text-muted);
    }

    /* Empty state */
    .empty-state {
      display: flex; flex-direction: column; align-items: center; justify-content: center;
      padding: var(--sp-16) var(--sp-4); gap: var(--sp-3); text-align: center;
    }
    .empty-glyph {
      font-family: var(--font-mono); font-size: 32px; color: var(--border);
      line-height: 1;
    }
    .empty-heading { font-family: var(--font-display); font-size: 16px; font-weight: 600; color: var(--text-secondary); }
    .empty-sub     { font-size: 13px; color: var(--text-muted); }
  `

  @state() private _releases: RoadmapRelease[] = []
  @state() private _itemsByRelease = new Map<string, RoadmapItem[]>()
  @state() private _epics: Epic[] = []
  @state() private _loading = true
  @state() private _error: string | null = null

  connectedCallback(): void {
    super.connectedCallback()
    this._load()
  }

  private async _load(): Promise<void> {
    this._loading = true; this._error = null
    try {
      const [releases, epics] = await Promise.all([
        RoadmapAPI.listReleases(),
        EpicAPI.listEpics(),
      ])
      this._releases = releases
      this._epics = epics
      const itemMap = new Map<string, RoadmapItem[]>()
      await Promise.all(releases.map(async r => {
        const items = await RoadmapAPI.listItems(r.ID)
        itemMap.set(r.ID, items ?? [])
      }))
      this._itemsByRelease = itemMap
    } catch (e) {
      this._error = e instanceof Error ? e.message : String(e)
    } finally {
      this._loading = false
    }
  }

  private _epicById(id: string): Epic | undefined {
    return this._epics.find(e => e.ID === id)
  }

  private _epicColor(status: string): string {
    const map: Record<string, string> = {
      active: 'var(--accent)', completed: 'var(--low)',
      draft: 'var(--text-muted)', cancelled: 'var(--high)',
    }
    return map[status] ?? 'var(--text-muted)'
  }

  private _releaseProgress(releaseId: string): { pct: number; done: number; total: number } {
    const items = this._itemsByRelease.get(releaseId) ?? []
    if (!items.length) return { pct: 0, done: 0, total: 0 }
    const done = items.filter(i => i.Status === 'completed').length
    return { pct: Math.round((done / items.length) * 100), done, total: items.length }
  }

  private _releaseEpicIds(releaseId: string): string[] {
    const items = this._itemsByRelease.get(releaseId) ?? []
    return [...new Set(items.flatMap(i => i.EpicIDs).filter(Boolean))]
  }

  private _navigateToEpics(): void {
    navigate('/epics')
  }

  render(): TemplateResult {
    if (this._loading) return html`<div class="loading">Loading roadmap…</div>`
    return html`
      ${this._error ? html`<div class="error-banner">${this._error}</div>` : ''}
      ${this._releases.length === 0 ? html`
        <div class="empty-state">
          <div class="empty-glyph">◇</div>
          <div class="empty-heading">No releases yet</div>
          <div class="empty-sub">Create a release to start planning the roadmap.</div>
        </div>
      ` : html`
        <div class="roadmap-grid">
          ${this._releases.map(r => {
            const prog = this._releaseProgress(r.ID)
            const epicIds = this._releaseEpicIds(r.ID)
            const items = this._itemsByRelease.get(r.ID) ?? []
            return html`
              <div class="release-lane">
                <div class="release-header">
                  <div class="release-tag">${r.ID}</div>
                  <div class="release-title">${r.Name}</div>
                  ${r.TargetDate ? html`<div class="release-date">Target: ${r.TargetDate.slice(0,10)}</div>` : ''}
                  <div class="progress-bar-wrap">
                    <div class="progress-meta">
                      <span class="progress-label">Progress</span>
                      <span class="progress-label">${prog.done}/${prog.total} items</span>
                    </div>
                    <div class="progress-track">
                      <div class="progress-fill" style="width:${prog.pct}%"></div>
                    </div>
                  </div>
                </div>
                <div class="release-body">
                  ${epicIds.length ? html`
                    <div>
                      <div class="section-label">Epics</div>
                      <div class="epics-list">
                        ${epicIds.map(eid => {
                          const epic = this._epicById(eid)
                          const color = this._epicColor(epic?.Status ?? 'draft')
                          return html`
                            <div class="epic-badge"
                              style="background:${color}18;color:${color}"
                              @click=${() => this._navigateToEpics()}>
                              <div class="epic-dot" style="background:${color}"></div>
                              ${eid}
                            </div>
                          `
                        })}
                      </div>
                    </div>
                  ` : ''}
                  ${items.length ? html`
                    <div>
                      <div class="section-label">Items (${items.length})</div>
                      <div class="items-list">
                        ${items.map(item => {
                          const color = ITEM_STATUS_COLOR[item.Status] ?? 'var(--text-muted)'
                          return html`
                            <div class="item-row">
                              <div class="item-dot" style="background:${color}"></div>
                              <span class="item-title">${item.Title}</span>
                              <span class="item-status">${item.Status}</span>
                            </div>
                          `
                        })}
                      </div>
                    </div>
                  ` : html`
                    <div class="section-label" style="color:var(--border)">No items</div>
                  `}
                </div>
              </div>
            `
          })}
        </div>
      `}
    `
  }
}

declare global {
  interface HTMLElementTagNameMap { 'kb-roadmap': KbRoadmap }
}
