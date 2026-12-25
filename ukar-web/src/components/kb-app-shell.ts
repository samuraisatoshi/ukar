import { LitElement, html, css, type TemplateResult } from 'lit'
import { customElement, state } from 'lit/decorators.js'
import { currentRoute, navigate, routeLabel, routeSub, type Route } from '../router'
import { sharedStyles } from '../styles/shared'
import { WorkspaceAPI, defaultWorkspaceId, hasActiveWorkspaceContext } from '../api/index'
import './kb-nav-sidebar'
import '../views/view-mission-control'
import '../views/view-board'
import '../views/view-sprints'
import '../views/view-epics'
import '../views/view-roadmap'
import '../views/view-explorer'
import '../views/view-health'
import '../views/view-codebase'
import '../views/view-ontology'
import '../views/view-governance'
import '../views/view-providers'

/**
 * Application shell — the console grid from the approved Mission Control mockup:
 * a sticky sidebar column plus a main column with a topbar (title · subtitle ·
 * vitals) and the routed content. Board/Sprints/Epics/Roadmap still mount the
 * legacy view components pending their own redesign waves; Mission Control is
 * already redesigned.
 */
@customElement('kb-app-shell')
export class KbAppShell extends LitElement {
  static styles = [
    sharedStyles,
    css`
      :host {
        display: grid;
        grid-template-columns: var(--sidebar-width) 1fr;
        min-height: 100vh;
        background: var(--bg-base);
      }

      main {
        display: flex;
        flex-direction: column;
        min-width: 0;
      }

      .topbar {
        height: var(--header-height);
        border-bottom: 1px solid var(--border);
        background: var(--bg-surface);
        display: flex;
        align-items: center;
        gap: var(--sp-4);
        padding: 0 var(--sp-6);
        position: sticky;
        top: 0;
        z-index: 5;
      }
      .topbar h1 {
        font-family: var(--font-display);
        font-size: 16px;
        font-weight: 700;
        letter-spacing: 0.02em;
        color: var(--text-primary);
      }
      .topbar .sub {
        font-family: var(--font-mono);
        font-size: 11.5px;
        color: var(--text-muted);
      }

      .vitals {
        margin-left: auto;
        display: flex;
        align-items: center;
        gap: var(--sp-5);
        font-family: var(--font-mono);
        font-size: 11.5px;
      }
      .vital {
        display: flex;
        align-items: center;
        gap: var(--sp-2);
        color: var(--text-secondary);
      }
      .vital b { color: var(--text-primary); font-weight: 600; }
      .enf {
        color: var(--good);
        border: 1px solid color-mix(in srgb, var(--good) 40%, transparent);
        padding: 2px 8px;
        border-radius: 20px;
      }

      .content {
        padding: var(--sp-6);
        display: flex;
        flex-direction: column;
        gap: var(--sp-6);
        max-width: 1440px;
        width: 100%;
      }

      .view-stub {
        display: flex;
        flex-direction: column;
        align-items: center;
        justify-content: center;
        gap: var(--sp-2);
        min-height: 60vh;
        text-align: center;
      }
      .view-stub-title {
        font-family: var(--font-display);
        font-size: 18px;
        font-weight: 600;
        color: var(--text-secondary);
      }
      .view-stub-note {
        font-family: var(--font-mono);
        font-size: 11px;
        letter-spacing: 0.06em;
        text-transform: uppercase;
        color: var(--text-muted);
      }

      @media (max-width: 960px) {
        :host { grid-template-columns: 1fr; }
        kb-nav-sidebar { display: none; }
        .vitals { display: none; }
      }
    `,
  ]

  @state() private _route: Route = currentRoute()

  /** Vitals — honest W1 defaults; Wave 2 wires live core/A2A/agent data. */
  @state() private _coreOnline = true
  @state() private _a2aStatus = ''
  @state() private _agentsActive: number | null = null
  @state() private _workspace = ''

  connectedCallback(): void {
    super.connectedCallback()
    window.addEventListener('kb-navigate', this._onNavigate)
    window.addEventListener('popstate', this._onPopState)
    void this._loadWorkspaceName()
  }

  private async _loadWorkspaceName(): Promise<void> {
    if (!hasActiveWorkspaceContext()) return
    const activeId = defaultWorkspaceId()
    if (!activeId) return
    try {
      const workspaces = await WorkspaceAPI.list()
      this._workspace = workspaces.find(w => w.id === activeId)?.name ?? activeId
    } catch {
      this._workspace = activeId
    }
  }

  disconnectedCallback(): void {
    super.disconnectedCallback()
    window.removeEventListener('kb-navigate', this._onNavigate)
    window.removeEventListener('popstate', this._onPopState)
  }

  private _onNavigate = (e: Event): void => {
    this._route = (e as CustomEvent<{ path: Route }>).detail.path
  }

  private _onPopState = (): void => {
    this._route = currentRoute()
  }

  private _stub(label: string, note: string): TemplateResult {
    return html`
      <div class="view-stub">
        <div class="view-stub-title">${label}</div>
        <div class="view-stub-note">${note}</div>
      </div>
    `
  }

  /** Routes whose views fetch workspace-scoped kanban data via X-Ukar-Workspace. */
  private static readonly CONTEXT_GATED_ROUTES = new Set<Route>(['/', '/board', '/sprints', '/epics', '/roadmap', '/explorer', '/codebase', '/ontology', '/governance', '/providers'])

  private _renderView(): TemplateResult {
    if (KbAppShell.CONTEXT_GATED_ROUTES.has(this._route) && !hasActiveWorkspaceContext()) {
      return this._stub('Select a workspace', 'choose a context under "Active workspace" in the sidebar to view data')
    }
    switch (this._route) {
      case '/':           return html`<view-mission-control></view-mission-control>`
      case '/board':      return html`<view-board></view-board>`
      case '/sprints':    return html`<view-sprints></view-sprints>`
      case '/epics':      return html`<view-epics></view-epics>`
      case '/roadmap':    return html`<view-roadmap></view-roadmap>`
      case '/explorer':   return html`<view-explorer></view-explorer>`
      case '/codebase':   return html`<view-codebase></view-codebase>`
      case '/ontology':   return html`<view-ontology></view-ontology>`
      case '/governance': return html`<view-governance></view-governance>`
      case '/providers': return html`<view-providers></view-providers>`
      case '/workspaces': return this._stub('Workspaces', 'planned — Wave 4 · CD-WEB-028')
      case '/agents':     return this._stub('Agents', 'planned — Wave 4 · CD-WEB-029/030')
      case '/deploy':     return this._stub('Deploy', 'planned — post-W1 · EP-115 data')
      case '/health':     return html`<view-health></view-health>`
    }
  }

  private _vitals(): TemplateResult {
    return html`
      <div class="vitals">
        <span class="vital"><span class="dot ${this._coreOnline ? 'on' : 'crit'}"></span>core <b>${this._coreOnline ? 'online' : 'offline'}</b></span>
        ${this._a2aStatus ? html`<span class="vital">A2A <span class="enf">${this._a2aStatus}</span></span>` : ''}
        ${this._agentsActive != null ? html`<span class="vital"><span class="dot live"></span>${this._agentsActive} agents <b>active</b></span>` : ''}
      </div>
    `
  }

  render(): TemplateResult {
    return html`
      <kb-nav-sidebar
        .activeRoute=${this._route}
        .workspace=${this._workspace}
        @kb-nav-select=${(e: CustomEvent<{ path: Route }>) => navigate(e.detail.path)}
      ></kb-nav-sidebar>
      <main>
        <div class="topbar">
          <h1>${routeLabel(this._route)}</h1>
          <span class="sub">${routeSub(this._route)}</span>
          ${this._vitals()}
        </div>
        <div class="content">
          ${this._renderView()}
        </div>
      </main>
    `
  }
}

declare global {
  interface HTMLElementTagNameMap {
    'kb-app-shell': KbAppShell
  }
}
