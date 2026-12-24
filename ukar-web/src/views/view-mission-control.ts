import { LitElement, html, css, type TemplateResult } from 'lit'
import { customElement, state } from 'lit/decorators.js'
import { sharedStyles } from '../styles/shared'
import {
  KanbanAPI,
  MissionAPI,
  SprintAPI,
  subscribeActivityFeed,
  type Sprint,
  type RosterSession,
  type ConsoleEvent,
  type Card,
} from '../api'
import { navigate } from '../router'
import { formatCompact } from '../format'
import '../components/kb-row-item'
import '../components/kb-event-feed'
import '../components/kb-burndown-spark'
import '../components/kb-list-group'
import '../components/kb-list-item'
import type { EventItem } from '../components/kb-event-feed'
import type { EventTagVariant } from '../components/kb-event-row'

function tagVariantFor(kind: ConsoleEvent['kind']): EventTagVariant {
  if (kind === 'a2a' || kind === 'card' || kind === 'deploy') return kind
  return 'gov' // 'gate' has no dedicated variant yet — reuse governance color
}

/**
 * kanban.card-assign stamps Card.Agent as `claude-code-session-<first 8 chars
 * of session_id>` for the claude-code client (the only pattern observed in
 * this workspace) — reproduced here so the Agents panel can join roster
 * sessions to their current doing card without a backend foreign key.
 */
function agentKeyFor(session: RosterSession): string {
  return session.client === 'claude-code'
    ? `claude-code-session-${session.session_id.slice(0, 8)}`
    : session.session_id
}

interface Tile {
  k: string
  v: string
  meta: string
  bar?: TemplateResult
}

function pct(part: number, total: number): number {
  return total > 0 ? Math.round((part / total) * 100) : 0
}

/**
 * Mission Control — the default landing view, faithful to the approved mockup:
 * a 5-tile vitals row, an Agents + Atividade grid, and a burndown / em-voo /
 * gates grid. All panels are wired to real core data (CD-WEB-019/020/021):
 * board-stats, roster, sprint-get, deploy manifests and token summary for the
 * tiles; Agents + a composed a2a/card activity stream; a 2-point burndown
 * (only real snapshot the backend supports), the doing/review mini-board and
 * an honest empty deploy-gates state (no pipeline runs in this workspace).
 */
@customElement('view-mission-control')
export class ViewMissionControl extends LitElement {
  static styles = [
    sharedStyles,
    css`
      :host { display: block; }

      .panel-body {
        flex: 1;
        display: flex;
        align-items: center;
        justify-content: center;
        min-height: 120px;
        padding: var(--sp-5);
      }
      .empty {
        text-align: center;
        font-family: var(--font-mono);
        font-size: 11px;
        line-height: 1.7;
        color: var(--text-muted);
      }
      .empty .soon {
        display: inline-block;
        margin-top: var(--sp-2);
        letter-spacing: 0.1em;
        text-transform: uppercase;
        color: var(--live);
        border: 1px solid color-mix(in srgb, var(--live) 40%, transparent);
        padding: 2px 8px;
        border-radius: 20px;
      }

      /* Two-tone composition bar (real sub-metric split, not a fabricated threshold) */
      .bar2 {
        display: flex;
        height: 4px;
        border-radius: 20px;
        overflow: hidden;
        margin-top: var(--sp-3);
        background: var(--bg-raised);
      }
      .bar2 > i { display: block; height: 100%; }
      .bar2 > i.a { background: var(--accent); }
      .bar2 > i.b { background: var(--good); }
      .stat .v.text { font-size: 17px; }

      /* Em voo can list dozens of doing/review cards — cap height so it
         never stretches its .grid3 row (and the sibling panels with it). */
      .rows-scroll { max-height: 420px; overflow-y: auto; }
    `,
  ]

  @state() private _loading = true
  @state() private _error: string | null = null
  @state() private _boardStats: Awaited<ReturnType<typeof MissionAPI.getBoardStats>> | null = null
  @state() private _agents = { online: 0, total: 0 }
  @state() private _activeSprint: Sprint | null = null
  @state() private _sprintProgress = { done: 0, total: 0 }
  @state() private _tokenSummary: Awaited<ReturnType<typeof MissionAPI.getTokenSummary>> | null = null
  @state() private _manifestCount = 0
  @state() private _agentSessions: RosterSession[] = []
  @state() private _inFlightByAgent = new Map<string, Card>()
  @state() private _activityEvents: ConsoleEvent[] = []
  @state() private _doingCards: Card[] = []
  @state() private _reviewCards: Card[] = []

  private _activityUnsub: (() => void) | null = null

  connectedCallback(): void {
    super.connectedCallback()
    void this._load()
  }

  disconnectedCallback(): void {
    super.disconnectedCallback()
    this._activityUnsub?.()
  }

  private async _load(): Promise<void> {
    try {
      const [boardStats, agentSessions, activeSprint, tokenSummary, manifestCount, doingCards, reviewCards] =
        await Promise.all([
          MissionAPI.getBoardStats(),
          MissionAPI.getWorkspaceAgentSessions(),
          SprintAPI.getActiveSprint(),
          MissionAPI.getTokenSummary(),
          MissionAPI.getManifestCount(),
          KanbanAPI.listCards({ status: 'doing' }),
          KanbanAPI.listCards({ status: 'review' }),
        ])
      this._boardStats = boardStats
      this._agentSessions = agentSessions
      this._agents = { online: agentSessions.filter(s => s.online).length, total: agentSessions.length }
      this._activeSprint = activeSprint
      this._tokenSummary = tokenSummary
      this._manifestCount = manifestCount
      this._doingCards = doingCards
      this._reviewCards = reviewCards
      this._inFlightByAgent = new Map(doingCards.filter(c => c.Agent).map(c => [c.Agent, c]))

      if (activeSprint) {
        const sprintCards = await KanbanAPI.listCards({ sprintId: activeSprint.ID })
        const done = sprintCards.filter(c => c.Status === 'done' || c.Status === 'closed').length
        this._sprintProgress = { done, total: sprintCards.length }
      }

      const onlineSession = agentSessions.find(s => s.online)
      this._activityUnsub = subscribeActivityFeed(
        events => {
          this._activityEvents = events
        },
        { agentId: onlineSession?.session_id },
      )
    } catch (err) {
      this._error = err instanceof Error ? err.message : String(err)
    } finally {
      this._loading = false
    }
  }

  private _bar2(aFrac: number): TemplateResult {
    const a = Math.round(aFrac * 100)
    return html`<div class="bar2"><i class="a" style="width:${a}%"></i><i class="b" style="width:${100 - a}%"></i></div>`
  }

  private _bar(frac: number): TemplateResult {
    return html`<div class="bar"><i style="width:${Math.round(frac * 100)}%"></i></div>`
  }

  private _tiles(): Tile[] {
    const bs = this._boardStats
    const inFlight = bs ? bs.ByStatus.doing + bs.ByStatus.review : 0
    const doingFrac = bs && inFlight > 0 ? bs.ByStatus.doing / inFlight : 0

    const ts = this._tokenSummary
    const totalTokens = ts ? ts.totalInput + ts.totalOutput : 0
    const inputFrac = ts && totalTokens > 0 ? ts.totalInput / totalTokens : 0

    const sprintPct = pct(this._sprintProgress.done, this._sprintProgress.total)

    return [
      {
        k: 'Cards em voo',
        v: String(inFlight),
        meta: bs ? `doing ${bs.ByStatus.doing} · review ${bs.ByStatus.review}` : '—',
        bar: bs ? this._bar2(doingFrac) : undefined,
      },
      {
        k: 'Agents online',
        v: String(this._agents.online),
        meta: `${this._agents.total} registered in this workspace`,
        bar: this._bar(pct(this._agents.online, Math.max(this._agents.total, 1)) / 100),
      },
      {
        k: 'Active sprint',
        v: this._activeSprint ? `${sprintPct}%` : '—',
        meta: this._activeSprint ? this._activeSprint.Name : 'no active sprint',
        bar: this._activeSprint ? this._bar(sprintPct / 100) : undefined,
      },
      {
        k: 'Deploy gates',
        v: '0',
        meta: `${this._manifestCount} manifest(s) configured · no pipeline running`,
      },
      {
        k: 'Tokens (total)',
        v: ts ? formatCompact(totalTokens) : '—',
        meta: ts ? `in ${formatCompact(ts.totalInput)} · out ${formatCompact(ts.totalOutput)}` : '—',
        bar: ts ? this._bar2(inputFrac) : undefined,
      },
    ]
  }

  private _renderAgentsPanel(): TemplateResult {
    return html`
      <div class="panel">
        <div class="panel-h">
          <h2>Agents</h2>
          <span class="count">${this._agentSessions.length}</span>
        </div>
        ${this._agentSessions.length
          ? html`
              <div class="rows">
                ${this._agentSessions.map(s => {
                  const task = this._inFlightByAgent.get(agentKeyFor(s))
                  return html`
                    <kb-row-item
                      item-id=${s.alias || s.session_id.slice(0, 8)}
                      title=${`${s.kind} · ${task ? `${task.ID} (doing)` : 'no task in doing'}`}
                      pill-label=${s.online ? 'online' : 'offline'}
                      pill-variant=${s.online ? 'done' : 'back'}
                    ></kb-row-item>
                  `
                })}
              </div>
            `
          : html`<div class="panel-body"><div class="empty">no agent registered in this workspace</div></div>`}
      </div>
    `
  }

  private _renderActivityPanel(): TemplateResult {
    const events: EventItem[] = this._activityEvents.map(e => ({
      time: new Date(e.at).toLocaleTimeString('en-US'),
      tagLabel: e.kind,
      tagVariant: tagVariantFor(e.kind),
      author: e.who || undefined,
      text: e.text,
    }))
    return html`
      <div class="panel">
        <div class="panel-h">
          <h2>Activity</h2>
          <span class="rt"><span class="dot live"></span>live · SSE</span>
        </div>
        <kb-event-feed .events=${events}></kb-event-feed>
      </div>
    `
  }

  private _renderBurndownPanel(): TemplateResult {
    const sprint = this._activeSprint
    const { done, total } = this._sprintProgress
    const remaining = total - done
    return html`
      <div class="panel">
        <div class="panel-h">
          <h2>Sprint burndown</h2>
          <span class="count">active sprint</span>
        </div>
        ${sprint
          ? html`
              <kb-burndown-spark
                .points=${[total, remaining]}
                .idealPoints=${[sprint.VelocityPlanned, 0]}
                legend-left=${`${remaining} remaining of ${total}`}
                legend-right=${`target: ${sprint.VelocityPlanned}`}
              ></kb-burndown-spark>
            `
          : html`<div class="panel-body"><div class="empty">no active sprint</div></div>`}
      </div>
    `
  }

  private _goToCard(c: Card): void {
    navigate('/sprints', { card: c.ID })
  }

  private _cardDetail(c: Card): string {
    const parts = [c.EpicID, c.SprintID, c.Priority].filter(Boolean)
    return parts.join(' · ')
  }

  private _renderCardGroup(label: string, cards: Card[], pillVariant: 'done' | 'prog' | 'back' | 'appr'): TemplateResult {
    return html`
      <kb-list-group label=${label} count=${cards.length}>
        ${cards.map(
          c => html`
            <kb-list-item
              header=${c.ID}
              subtitle=${c.Title}
              detail=${this._cardDetail(c)}
              pill-label=${c.Status}
              pill-variant=${pillVariant}
              @item-click=${() => this._goToCard(c)}
            ></kb-list-item>
          `,
        )}
      </kb-list-group>
    `
  }

  private _renderInFlightPanel(): TemplateResult {
    return html`
      <div class="panel">
        <div class="panel-h">
          <h2>In flight</h2>
          <span class="count">doing / review</span>
        </div>
        ${this._doingCards.length || this._reviewCards.length
          ? html`
              <div class="rows-scroll">
                ${this._doingCards.length ? this._renderCardGroup('Doing', this._doingCards, 'prog') : ''}
                ${this._reviewCards.length ? this._renderCardGroup('Review', this._reviewCards, 'appr') : ''}
              </div>
            `
          : html`<div class="panel-body"><div class="empty">nothing in doing/review right now</div></div>`}
      </div>
    `
  }

  private _renderGatesPanel(): TemplateResult {
    return html`
      <div class="panel">
        <div class="panel-h">
          <h2>Deploy gates</h2>
          <span class="count">→ prod</span>
        </div>
        <div class="panel-body">
          <div class="empty">
            no active gate<br />${this._manifestCount} manifest(s) configured · no pipeline running
          </div>
        </div>
      </div>
    `
  }

  render(): TemplateResult {
    if (this._error) {
      return html`<div class="empty">failed to load vitals: ${this._error}</div>`
    }

    return html`
      <div class="stats">
        ${this._loading
          ? Array.from({ length: 5 }).map(
              () => html`<div class="stat"><div class="k">loading…</div><div class="v">—</div></div>`,
            )
          : this._tiles().map(
              t => html`
                <div class="stat">
                  <div class="k">${t.k}</div>
                  <div class="v">${t.v}</div>
                  <div class="m">${t.meta}</div>
                  ${t.bar ?? ''}
                </div>
              `,
            )}
      </div>

      <div class="grid2">
        ${this._renderAgentsPanel()}
        ${this._renderActivityPanel()}
      </div>

      <div class="grid3">
        ${this._renderBurndownPanel()}
        ${this._renderInFlightPanel()}
        ${this._renderGatesPanel()}
      </div>
    `
  }
}

declare global {
  interface HTMLElementTagNameMap {
    'view-mission-control': ViewMissionControl
  }
}
