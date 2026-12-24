import { LitElement, html, css, type TemplateResult } from 'lit'
import { customElement, state } from 'lit/decorators.js'
import { KanbanAPI, SprintAPI, CardTaskAPI, TokenAPI, VaultAPI, subscribeSwarmEvents } from '../api/index'
import { toolPost, ApiError } from '../api/client'
import type { Card, CardStatus } from '../api/types'
import type { CardTaskSummary, TaskContract } from '../api/cardtasks'
import type { GateMeta, GitStateView, ScopeDoc, TokenInfo } from '../components/board-types'
import type { SSESubscription } from '../api/sse'
import '../components/kb-board'
import '../components/kb-card-detail'

const COLUMNS: { status: CardStatus; label: string }[] = [
  { status: 'backlog', label: 'Backlog' },
  { status: 'grooming', label: 'Grooming' },
  { status: 'ready', label: 'Ready' },
  { status: 'doing', label: 'Doing' },
  { status: 'review', label: 'Review' },
  { status: 'tested', label: 'Tested' },
  { status: 'done', label: 'Done' },
]

/** Card.GitState (CommittedAt/PushedAt/MergedAt timestamps) → kb-card-meta's
 * GitStateView (commit→push→merge progression). There is no commit-hash
 * field anywhere in the system (CD-WEB-023) — `committed` shows the real
 * CommittedAt timestamp, never a fabricated hash. */
function gitStateView(g: Card['GitState'] | undefined): GitStateView | null {
  if (!g) return null
  return {
    committed: g.CommittedAt ?? undefined,
    pushed: !!g.PushedAt,
    merged: !!g.MergedAt,
  }
}

interface GateDTO {
  phase?: string
  name?: string
  required?: boolean
  auto?: boolean
  auto_verify?: boolean
}

/**
 * Board view — the smart container. Fetches the real kanban data and injects it
 * into the dumb presentational components (kb-board, kb-card-detail).
 * Git state (CD-WEB-023) comes from Card.GitState's CommittedAt/PushedAt/
 * MergedAt timestamps — no commit-hash field exists anywhere in the system,
 * so `committed` shows the timestamp, never a fabricated hash. Scope doc
 * (CD-WEB-024) is fetched from the vault at Card.ScopeDoc via vault.read-raw
 * + vault.read-frontmatter (VaultAPI.readScopeDoc) — null when ScopeDoc is
 * unset or the vault read fails, so the detail renders an honest empty state,
 * never fabricated content.
 * Tokens are real now (token.card-report, CD-WEB-TOKENS-PER-ELEMENT) — most
 * cards still show the empty state because per-card attribution is broken at
 * the source (see that card's description), not because this view fakes it.
 */
@customElement('view-board')
export class ViewBoard extends LitElement {
  static styles = css`
    :host { display: block; }
    .loading, .error-banner {
      font-family: var(--font-mono);
      font-size: 13px;
      padding: var(--sp-4) var(--sp-5);
    }
    .loading { color: var(--text-muted); }
    .error-banner {
      background: color-mix(in srgb, var(--crit) 10%, transparent);
      border: 1px solid color-mix(in srgb, var(--crit) 30%, transparent);
      border-radius: var(--radius-md);
      color: var(--high);
      margin-bottom: var(--sp-4);
    }
  `

  @state() private _cards: Card[] = []
  @state() private _loading = true
  @state() private _error: string | null = null
  @state() private _selectedCard: Card | null = null
  @state() private _tasks: CardTaskSummary[] = []
  @state() private _contract: TaskContract | null = null
  @state() private _selectedTaskId = ''
  @state() private _gates: GateMeta[] = []
  @state() private _tokens: TokenInfo | null = null
  @state() private _gitState: GitStateView | null = null
  @state() private _scope: ScopeDoc | null = null

  private _sseSub: SSESubscription | null = null

  connectedCallback(): void {
    super.connectedCallback()
    void this._load()
  }

  disconnectedCallback(): void {
    super.disconnectedCallback()
    this._sseSub?.unsubscribe()
  }

  private async _load(): Promise<void> {
    this._loading = true
    this._error = null
    try {
      this._cards = await KanbanAPI.listCards({})
      this._startSSE()
    } catch (e) {
      this._error = e instanceof Error ? e.message : String(e)
    } finally {
      this._loading = false
    }
  }

  private _startSSE(): void {
    this._sseSub?.unsubscribe()
    SprintAPI.getActiveSprint()
      .then(sprint => {
        if (!sprint) return
        this._sseSub = subscribeSwarmEvents(sprint.ID, () => void this._refreshCards())
      })
      .catch(() => {})
  }

  private async _refreshCards(): Promise<void> {
    try {
      this._cards = await KanbanAPI.listCards({})
    } catch {
      /* keep last good state on transient failure */
    }
  }

  /** CD-WEB-026 AC1: drag-and-drop calls kanban.card-move; an invalid FSM transition surfaces the real backend error. */
  private async _onCardDrop(cardId: string, to: CardStatus): Promise<void> {
    this._error = null
    try {
      await KanbanAPI.moveCard(cardId, to)
      await this._refreshCards()
    } catch (e) {
      this._error =
        e instanceof ApiError && e.body && typeof e.body === 'object' && 'error' in e.body
          ? String((e.body as { error: unknown }).error)
          : e instanceof Error
            ? e.message
            : String(e)
    }
  }

  /** CD-WEB-026 AC2: inline create (replaces CD-WEB-006's HTMX form); the new card lands in backlog and the list re-fetches. */
  private async _onCardCreate(title: string): Promise<void> {
    this._error = null
    try {
      await KanbanAPI.createCard(title)
      await this._refreshCards()
    } catch (e) {
      this._error = e instanceof Error ? e.message : String(e)
    }
  }

  private get _columns(): { status: string; label: string; cards: Card[] }[] {
    return COLUMNS.map(c => ({
      status: c.status,
      label: c.label,
      cards: this._cards.filter(card => card.Status === c.status),
    }))
  }

  private async _onCardOpen(cardId: string): Promise<void> {
    this._selectedTaskId = ''
    this._contract = null
    // Optimistic: show the card we already have while the full one loads.
    this._selectedCard = this._cards.find(c => c.ID === cardId) ?? null
    this._tokens = null
    this._gitState = null
    this._scope = null
    const [card, tasks, gates, tokens] = await Promise.all([
      KanbanAPI.getCard(cardId).catch(() => this._selectedCard),
      CardTaskAPI.list(cardId).catch(() => [] as CardTaskSummary[]),
      this._loadGates(cardId),
      this._loadTokens(cardId),
    ])
    this._selectedCard = card
    this._tasks = tasks
    this._gates = gates
    this._tokens = tokens
    this._gitState = card ? gitStateView(card.GitState) : null
    this._scope = card ? await VaultAPI.readScopeDoc(card.ScopeDoc) : null
  }

  private async _loadTokens(cardId: string): Promise<TokenInfo | null> {
    try {
      const [report] = await TokenAPI.getCardReport(cardId)
      if (!report) return { totalInput: 0, totalOutput: 0, recordCount: 0, costUsd: 0 }
      return {
        totalInput: report.totalInput,
        totalOutput: report.totalOutput,
        recordCount: report.recordCount,
        costUsd: report.costUsd,
      }
    } catch {
      return null
    }
  }

  private async _loadGates(cardId: string): Promise<GateMeta[]> {
    try {
      const res = await toolPost<{ gates?: GateDTO[] }>('kanban.gate-list', { card_id: cardId })
      return (res.gates ?? []).map(g => ({
        phase: g.phase ?? '',
        name: g.name ?? '',
        required: g.required ?? false,
        auto: g.auto ?? g.auto_verify ?? false,
      }))
    } catch {
      return []
    }
  }

  private async _onTaskSelect(taskId: string): Promise<void> {
    this._selectedTaskId = taskId
    try {
      this._contract = await CardTaskAPI.get(taskId)
    } catch {
      this._contract = null
    }
  }

  private _onClose(): void {
    this._selectedCard = null
    this._contract = null
    this._selectedTaskId = ''
  }

  render(): TemplateResult {
    if (this._loading) {
      return html`<div class="loading">Loading board…</div>`
    }
    return html`
      ${this._error ? html`<div class="error-banner">${this._error}</div>` : ''}
      <kb-board
        .columns=${this._columns}
        .selectedId=${this._selectedCard?.ID ?? ''}
        @card-open=${(e: CustomEvent<{ cardId: string }>) => void this._onCardOpen(e.detail.cardId)}
        @card-drop=${(e: CustomEvent<{ cardId: string; to: string }>) =>
          void this._onCardDrop(e.detail.cardId, e.detail.to as CardStatus)}
        @card-create-request=${(e: CustomEvent<{ title: string }>) => void this._onCardCreate(e.detail.title)}
      ></kb-board>
      <kb-card-detail
        .card=${this._selectedCard}
        .tasks=${this._tasks}
        .contract=${this._contract}
        .selectedTaskId=${this._selectedTaskId}
        .gates=${this._gates}
        .gitState=${this._gitState}
        .tokens=${this._tokens}
        .scope=${this._scope}
        @task-select=${(e: CustomEvent<{ taskId: string }>) => void this._onTaskSelect(e.detail.taskId)}
        @detail-close=${() => this._onClose()}
      ></kb-card-detail>
    `
  }
}

declare global {
  interface HTMLElementTagNameMap { 'view-board': ViewBoard }
}
