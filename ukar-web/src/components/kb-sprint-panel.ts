import { LitElement, html, css, type TemplateResult } from 'lit'
import { customElement, state } from 'lit/decorators.js'
import { SprintAPI, KanbanAPI, TokenAPI, type Sprint, type SprintStatus, type Card } from '../api/index'
import { formatCompact } from '../format'
// kb-card-detail wiring removed in Round 3 (view rebuilt in Round 5)

const STATUS_COLOR: Record<string, string> = {
  active:    'var(--live)',
  planning:  'var(--low)',
  closed:    'var(--text-muted)',
  cancelled: 'var(--high)',
}

type StatusFilter = SprintStatus | 'all'

const PAGE_SIZE = 20

const FILTERS: Array<{ key: StatusFilter; label: string }> = [
  { key: 'active', label: 'Ativas' },
  { key: 'planning', label: 'Planejamento' },
  { key: 'closed', label: 'Fechadas' },
  { key: 'cancelled', label: 'Canceladas' },
  { key: 'all', label: 'All' },
]

@customElement('kb-sprint-panel')
export class KbSprintPanel extends LitElement {
  static styles = css`
    :host { display: flex; flex-direction: column; gap: var(--sp-4); }

    .error-banner {
      background: rgba(248,113,113,.1); border: 1px solid rgba(248,113,113,.3);
      border-radius: var(--radius-md); padding: var(--sp-3) var(--sp-4);
      color: var(--high); font-size: 13px;
    }

    .loading { color: var(--text-muted); font-family: var(--font-mono); font-size: 12px; padding: var(--sp-4); }

    .sprint-card {
      background: var(--bg-surface);
      border: 1px solid var(--border);
      border-radius: var(--radius-lg);
      overflow: hidden;
      transition: border-color var(--transition);
    }
    .sprint-card.active { border-color: var(--live); box-shadow: 0 0 0 1px var(--live-glow); }

    .sprint-header {
      display: flex; align-items: center; gap: var(--sp-3);
      padding: var(--sp-4) var(--sp-5);
      cursor: pointer;
      user-select: none;
    }
    .sprint-header:hover { background: var(--bg-hover); }

    .status-pip {
      width: 8px; height: 8px; border-radius: 50%; flex-shrink: 0;
    }

    .sprint-name {
      font-family: var(--font-display);
      font-size: 14px; font-weight: 600;
      color: var(--text-primary); flex: 1;
    }

    .sprint-meta {
      display: flex; align-items: center; gap: var(--sp-3);
    }

    .velocity {
      font-family: var(--font-mono); font-size: 11px; color: var(--text-muted);
    }
    .velocity strong { color: var(--text-secondary); }

    .token-badge {
      font-family: var(--font-mono); font-size: 10px; color: var(--accent);
      background: color-mix(in srgb, var(--accent) 12%, transparent);
      padding: 1px 6px; border-radius: 3px; flex-shrink: 0;
    }

    .status-badge {
      font-size: 10px; font-family: var(--font-mono); font-weight: 500;
      text-transform: uppercase; letter-spacing: .05em;
      padding: 2px 7px; border-radius: 3px;
    }

    .chevron { color: var(--text-muted); font-size: 12px; transition: transform var(--transition); }
    .chevron.open { transform: rotate(90deg); }

    .progress-wrap { padding: 0 var(--sp-5) var(--sp-3); }
    .progress-track { height: 3px; background: var(--border); border-radius: 2px; overflow: hidden; }
    .progress-fill { height: 100%; background: var(--live); border-radius: 2px; transition: width .4s ease; }

    .sprint-cards {
      border-top: 1px solid var(--border);
      padding: var(--sp-3) var(--sp-5);
      display: flex; flex-direction: column; gap: var(--sp-2);
    }

    .card-row {
      display: flex; align-items: center; gap: var(--sp-3);
      padding: var(--sp-2) var(--sp-3);
      border-radius: var(--radius-sm);
      cursor: pointer;
      transition: background var(--transition);
    }
    .card-row:hover { background: var(--bg-hover); }
    .card-row.focused { outline: 2px solid var(--accent); background: var(--bg-hover); }

    .card-id { font-family: var(--font-mono); font-size: 11px; color: var(--accent); flex-shrink: 0; }
    .card-title { font-size: 13px; color: var(--text-primary); flex: 1; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }

    .status-chip {
      font-size: 10px; font-family: var(--font-mono);
      padding: 1px 6px; border-radius: 3px; flex-shrink: 0;
    }
    .chip-doing   { background: rgba(6,182,212,.12);  color: var(--accent); }
    .chip-review  { background: rgba(245,158,11,.12); color: var(--live); }
    .chip-done, .chip-closed { background: rgba(96,165,250,.1); color: var(--low); }
    .chip-backlog, .chip-grooming, .chip-ready { background: var(--bg-raised); color: var(--text-muted); }

    .empty { color: var(--text-muted); font-family: var(--font-mono); font-size: 12px; padding: var(--sp-3) 0; }

    .toolbar {
      display: flex;
      align-items: center;
      gap: var(--sp-3);
      flex-wrap: wrap;
    }
    .filters { display: flex; gap: var(--sp-2); flex-wrap: wrap; }
    .filter-chip {
      font-family: var(--font-mono);
      font-size: 11px;
      padding: 4px 10px;
      border-radius: 20px;
      border: 1px solid var(--border);
      background: var(--bg-surface);
      color: var(--text-secondary);
      cursor: pointer;
    }
    .filter-chip:hover { background: var(--bg-hover); }
    .filter-chip.active { border-color: var(--accent); color: var(--accent); background: color-mix(in srgb, var(--accent) 12%, transparent); }

    .search {
      margin-left: auto;
      background: var(--bg-surface);
      border: 1px solid var(--border);
      border-radius: var(--radius-md);
      padding: 4px 10px;
      font-family: var(--font-mono);
      font-size: 12px;
      color: var(--text-primary);
      min-width: 220px;
    }
    .search::placeholder { color: var(--text-muted); }

    .sort-note {
      font-family: var(--font-mono);
      font-size: 10.5px;
      color: var(--text-muted);
    }

    .pager {
      display: flex;
      align-items: center;
      justify-content: space-between;
      padding: var(--sp-2) 0;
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
  `

  @state() private _items: Sprint[] = []
  @state() private _total = 0
  @state() private _counts: Partial<Record<StatusFilter, number>> = {}
  @state() private _expanded = new Set<string>()
  @state() private _cardsCache = new Map<string, Card[]>()
  @state() private _loadingCards = new Set<string>()
  @state() private _cardTokens = new Map<string, { totalInput: number; totalOutput: number }>()
  @state() private _sprintTokens = new Map<string, { totalInput: number; totalOutput: number }>()
  @state() private _loading = true
  @state() private _error: string | null = null
  @state() private _focusCardId: string | null = null
  @state() private _statusFilter: StatusFilter = 'active'
  @state() private _search = ''
  @state() private _page = 0
  // card detail removed (Round 3): Sprints view is rebuilt in Round 5

  private _searchDebounce: ReturnType<typeof setTimeout> | null = null

  connectedCallback(): void {
    super.connectedCallback()
    this._focusCardId = new URLSearchParams(window.location.search).get('card')
    void this._init()
  }

  /**
   * Boots the page. With no deep-link target this just loads counts + page 0
   * of the default filter. With ?card=ID, it resolves that card's sprint
   * directly (card-get → sprint-get, two cheap single-row fetches) and uses
   * the sprint's own ID as the search term — the matching sprint always
   * lands on page 0 of its own status filter, so no index/offset math over
   * a potentially huge status bucket is ever needed (CD-WEB-SPRINTS-
   * PAGE-FILTER-REDESIGN: the web app must never pull the whole table).
   */
  private async _init(): Promise<void> {
    void this._loadCounts()
    void this._loadTokenReports()
    let focusSprintId = ''
    if (this._focusCardId) {
      try {
        const card = await KanbanAPI.getCard(this._focusCardId)
        focusSprintId = card.SprintID
        if (focusSprintId) {
          const sprint = await SprintAPI.getSprint(focusSprintId)
          this._statusFilter = sprint.Status
          this._search = sprint.ID
          this._expanded.add(sprint.ID)
        }
      } catch {
        /* card/sprint not found — fall through to the default Ativas view */
      }
    }
    await this._loadPage()
    if (focusSprintId) await this._ensureCardsLoaded(focusSprintId)
  }

  private async _loadCounts(): Promise<void> {
    const results = await Promise.all(
      FILTERS.map(f =>
        SprintAPI.listSprintsPage({ status: f.key === 'all' ? undefined : f.key, limit: 1 }).then(
          p => [f.key, p.total] as const,
          () => [f.key, 0] as const,
        ),
      ),
    )
    this._counts = Object.fromEntries(results)
  }

  /**
   * Bulk token reports — one fetch each for every card/sprint with any
   * recorded usage, not one request per row. Cheap today because real
   * per-card/sprint attribution is broken at the source (see this card's
   * description), so these lists are tiny; still the right shape once
   * attribution is fixed and they grow.
   */
  private async _loadTokenReports(): Promise<void> {
    try {
      const [cards, sprints] = await Promise.all([TokenAPI.getCardReport(), TokenAPI.getSprintReport()])
      this._cardTokens = new Map(cards.map(c => [c.cardId, { totalInput: c.totalInput, totalOutput: c.totalOutput }]))
      this._sprintTokens = new Map(sprints.map(s => [s.sprintId, { totalInput: s.totalInput, totalOutput: s.totalOutput }]))
    } catch {
      /* honest empty state — no token badges rendered */
    }
  }

  private async _loadPage(): Promise<void> {
    this._loading = true; this._error = null
    try {
      const { items, total } = await SprintAPI.listSprintsPage({
        status: this._statusFilter === 'all' ? undefined : this._statusFilter,
        q: this._search.trim() || undefined,
        limit: PAGE_SIZE,
        offset: this._page * PAGE_SIZE,
      })
      this._items = items
      this._total = total
      const active = items.find(s => s.Status === 'active')
      if (!this._focusCardId && active) {
        this._expanded.add(active.ID)
        void this._ensureCardsLoaded(active.ID)
      }
    } catch (e) {
      this._error = e instanceof Error ? e.message : String(e)
    } finally {
      this._loading = false
      if (this._focusCardId) {
        await this.updateComplete
        requestAnimationFrame(() => {
          this.shadowRoot?.querySelector('.card-row.focused')?.scrollIntoView({ block: 'center' })
        })
      }
    }
  }

  private async _ensureCardsLoaded(sprintId: string): Promise<void> {
    if (!sprintId || this._cardsCache.has(sprintId) || this._loadingCards.has(sprintId)) return
    this._loadingCards.add(sprintId)
    try {
      const cards = await KanbanAPI.listCards({ sprintId })
      this._cardsCache.set(sprintId, cards)
    } catch {
      this._cardsCache.set(sprintId, [])
    } finally {
      this._loadingCards.delete(sprintId)
      this.requestUpdate()
    }
  }

  private get _pageCount(): number {
    return Math.max(1, Math.ceil(this._total / PAGE_SIZE))
  }

  private _setFilter(key: StatusFilter): void {
    this._statusFilter = key
    this._page = 0
    void this._loadPage()
  }

  private _onSearch(e: Event): void {
    const value = (e.target as HTMLInputElement).value
    this._search = value
    if (this._searchDebounce) clearTimeout(this._searchDebounce)
    this._searchDebounce = setTimeout(() => {
      this._page = 0
      void this._loadPage()
    }, 300)
  }

  private _goToPage(page: number): void {
    this._page = page
    void this._loadPage()
  }

  private _velocity(s: Sprint): number {
    if (!s.VelocityPlanned) return 0
    return Math.min(100, Math.round((s.VelocityActual / s.VelocityPlanned) * 100))
  }

  private _toggle(id: string): void {
    const next = new Set(this._expanded)
    if (next.has(id)) {
      next.delete(id)
    } else {
      next.add(id)
      void this._ensureCardsLoaded(id)
    }
    this._expanded = next
  }

  render(): TemplateResult {
    if (this._loading) return html`<div class="loading">Loading sprints…</div>`

    const pageCount = this._pageCount
    const page = Math.min(this._page, pageCount - 1)
    const start = page * PAGE_SIZE

    return html`
      ${this._error ? html`<div class="error-banner">${this._error}</div>` : ''}

      <div class="toolbar">
        <div class="filters">
          ${FILTERS.map(
            f => html`
              <button
                class="filter-chip ${this._statusFilter === f.key ? 'active' : ''}"
                @click=${() => this._setFilter(f.key)}
              >${f.label} (${this._counts[f.key] ?? '…'})</button>
            `,
          )}
        </div>
        <input
          class="search"
          type="search"
          placeholder="Search by name or ID…"
          .value=${this._search}
          @input=${this._onSearch}
        />
      </div>
      <div class="sort-note">newest first (server) · ${this._total} sprint(s) in this filter</div>

      ${this._items.length ? '' : html`<div class="empty">No sprint matches this filter or search.</div>`}

      ${this._items.map(s => {
        const isActive = s.Status === 'active'
        const isOpen = this._expanded.has(s.ID)
        const pct = this._velocity(s)
        const cards = this._cardsCache.get(s.ID)
        const color = STATUS_COLOR[s.Status] ?? 'var(--text-muted)'
        return html`
          <div class="sprint-card ${isActive ? 'active' : ''}">
            <div class="sprint-header" @click=${() => this._toggle(s.ID)}>
              <div class="status-pip" style="background:${color}"></div>
              <span class="sprint-name">${s.Name || s.ID}</span>
              <div class="sprint-meta">
                ${s.VelocityPlanned ? html`
                  <span class="velocity"><strong>${s.VelocityActual}</strong>/${s.VelocityPlanned} pts</span>
                ` : ''}
                ${this._sprintTokens.has(s.ID) ? html`
                  <span class="token-badge">${formatCompact(
                    this._sprintTokens.get(s.ID)!.totalInput + this._sprintTokens.get(s.ID)!.totalOutput,
                  )} tok</span>
                ` : ''}
                <span class="status-badge" style="background:${color}1a;color:${color}">${s.Status}</span>
              </div>
              <span class="chevron ${isOpen ? 'open' : ''}">›</span>
            </div>
            ${s.VelocityPlanned ? html`
              <div class="progress-wrap">
                <div class="progress-track">
                  <div class="progress-fill" style="width:${pct}%"></div>
                </div>
              </div>
            ` : ''}
            ${isOpen ? html`
              <div class="sprint-cards">
                ${cards === undefined
                  ? html`<div class="empty">Loading cards…</div>`
                  : cards.length
                    ? cards.map(c => html`
                        <div class="card-row ${c.ID === this._focusCardId ? 'focused' : ''}">
                          <span class="card-id">${c.ID}</span>
                          <span class="card-title">${c.Title}</span>
                          ${this._cardTokens.has(c.ID) ? html`
                            <span class="token-badge">${formatCompact(
                              this._cardTokens.get(c.ID)!.totalInput + this._cardTokens.get(c.ID)!.totalOutput,
                            )} tok</span>
                          ` : ''}
                          <span class="status-chip chip-${c.Status}">${c.Status}</span>
                        </div>
                      `)
                    : html`<div class="empty">No cards assigned</div>`}
              </div>
            ` : ''}
          </div>
        `
      })}

      ${pageCount > 1
        ? html`
            <div class="pager">
              <span>${this._total ? start + 1 : 0}–${start + this._items.length} of ${this._total}</span>
              <span>
                <button ?disabled=${page === 0} @click=${() => this._goToPage(page - 1)}>‹ previous</button>
                <button ?disabled=${page >= pageCount - 1} @click=${() => this._goToPage(page + 1)}>next ›</button>
              </span>
            </div>
          `
        : ''}
    `
  }
}

declare global {
  interface HTMLElementTagNameMap { 'kb-sprint-panel': KbSprintPanel }
}
