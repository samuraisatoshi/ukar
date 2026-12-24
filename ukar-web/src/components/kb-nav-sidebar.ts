import { LitElement, html, css, type TemplateResult } from 'lit'
import { customElement, property, state } from 'lit/decorators.js'
import { NAV_SECTIONS, routesBySection, type Route } from '../router'
import { GUIDE_LINKS } from '../guides'
import { sharedStyles } from '../styles/shared'
import { getStoredTheme, setTheme, type Theme } from '../theme'
import './kb-workspace-switcher'

/** Optional per-route badge (count) shown at the right of a nav item. */
export interface NavBadge {
  text: string
  live?: boolean
}

@customElement('kb-nav-sidebar')
export class KbNavSidebar extends LitElement {
  static styles = [
    sharedStyles,
    css`
      :host {
        display: flex;
        flex-direction: column;
        background: var(--bg-surface);
        border-right: 1px solid var(--border);
        height: 100vh;
        position: sticky;
        top: 0;
        font-family: var(--font-body);
      }

      .brand {
        display: flex;
        align-items: center;
        gap: var(--sp-3);
        height: var(--header-height);
        padding: 0 var(--sp-5);
        border-bottom: 1px solid var(--border);
        font-family: var(--font-display);
        text-decoration: none;
      }
      .brand .mark {
        width: 26px;
        height: 26px;
        display: inline-flex;
        align-items: center;
        justify-content: center;
        flex: 0 0 auto;
        filter: drop-shadow(0 0 10px var(--accent-glow));
      }
      .brand .mark svg { width: 100%; height: 100%; }
      .brand b { font-size: 15px; font-weight: 700; letter-spacing: 0.06em; color: var(--text-primary); }
      .brand span { color: var(--text-muted); font-size: 15px; font-weight: 600; }

      .ws {
        position: relative;
        padding: var(--sp-4) var(--sp-5);
        border-bottom: 1px solid var(--border-dim);
        cursor: pointer;
      }
      .ws:hover { background: var(--bg-hover); }
      .ws .lbl {
        font-family: var(--font-mono);
        font-size: 10px;
        letter-spacing: 0.14em;
        text-transform: uppercase;
        color: var(--text-muted);
      }
      .ws .val {
        display: flex;
        align-items: center;
        gap: var(--sp-2);
        margin-top: var(--sp-2);
        font-family: var(--font-mono);
        font-size: 12.5px;
        color: var(--text-primary);
      }
      .ws .caret { margin-left: auto; color: var(--text-muted); transition: transform var(--transition); }
      .ws .caret.open { transform: rotate(180deg); }

      nav {
        padding: var(--sp-3);
        display: flex;
        flex-direction: column;
        gap: 2px;
        flex: 1;
        overflow: auto;
      }
      .nav-sec {
        font-family: var(--font-mono);
        font-size: 10px;
        letter-spacing: 0.14em;
        text-transform: uppercase;
        color: var(--text-muted);
        padding: var(--sp-4) var(--sp-3) var(--sp-2);
      }

      .nav-item {
        display: flex;
        align-items: center;
        gap: var(--sp-3);
        padding: var(--sp-2) var(--sp-3);
        border-radius: var(--radius-md);
        color: var(--text-secondary);
        cursor: pointer;
        transition: var(--transition);
        font-size: 13.5px;
        border: 0;
        background: none;
        width: 100%;
        text-align: left;
        font-family: inherit;
      }
      .nav-item svg { width: 16px; height: 16px; flex: 0 0 auto; stroke: currentColor; fill: none; stroke-width: 1.75; }
      .nav-item:hover { background: var(--bg-hover); color: var(--text-primary); }
      .nav-item.on { background: var(--accent-glow); color: var(--accent); box-shadow: inset 2px 0 0 var(--accent); }
      .nav-item:focus-visible { outline: 2px solid var(--accent); outline-offset: -2px; }
      .nav-item .badge {
        margin-left: auto;
        font-family: var(--font-mono);
        font-size: 10.5px;
        background: var(--bg-raised);
        color: var(--text-secondary);
        padding: 1px 6px;
        border-radius: 20px;
      }
      .nav-item .badge.live { background: var(--live-glow); color: var(--live); }
      a.nav-item { box-sizing: border-box; text-decoration: none; }
      .nav-item .ext { margin-left: auto; font-size: 12px; color: var(--text-muted); }

      .side-foot {
        border-top: 1px solid var(--border);
        padding: var(--sp-4) var(--sp-5);
        display: flex;
        flex-direction: column;
        gap: var(--sp-2);
      }
      .core-stat {
        display: flex;
        align-items: center;
        gap: var(--sp-2);
        font-family: var(--font-mono);
        font-size: 11.5px;
        color: var(--text-secondary);
      }

      .theme-group {
        display: flex;
        gap: 2px;
        padding: 2px;
        background: var(--bg-base);
        border: 1px solid var(--border);
        border-radius: var(--radius-md);
      }
      .theme-btn {
        flex: 1;
        display: flex;
        align-items: center;
        justify-content: center;
        gap: 4px;
        padding: 5px 0;
        border: 0;
        border-radius: 6px;
        background: none;
        color: var(--text-muted);
        cursor: pointer;
        transition: var(--transition);
        font-family: inherit;
      }
      .theme-btn svg { width: 13px; height: 13px; stroke: currentColor; fill: none; stroke-width: 2; }
      .theme-btn:hover { color: var(--text-secondary); }
      .theme-btn.on { background: var(--bg-raised); color: var(--accent); }
    `,
  ]

  @property({ type: String }) activeRoute: Route = '/'
  /** Active workspace name shown in the header selector. */
  @property({ type: String }) workspace = ''
  /** Per-route count badges; wired live by Mission Control (Wave 2). */
  @property({ attribute: false }) badges: Partial<Record<Route, NavBadge>> = {}
  /** ukar-core endpoint the SPA talks to. */
  @property({ type: String }) coreEndpoint =
    typeof window !== 'undefined' && window.location.host ? window.location.host : '127.0.0.1:6583'
  /** A2A enforcement status line; empty until wired (Wave 2). */
  @property({ type: String }) a2aStatus = ''

  @state() private _theme: Theme = getStoredTheme()
  @state() private _wsSwitcherOpen = false

  connectedCallback(): void {
    super.connectedCallback()
    document.addEventListener('click', this._onDocClick)
  }

  disconnectedCallback(): void {
    super.disconnectedCallback()
    document.removeEventListener('click', this._onDocClick)
  }

  private _onDocClick = (): void => {
    if (this._wsSwitcherOpen) this._wsSwitcherOpen = false
  }

  private _toggleWsSwitcher(e: Event): void {
    e.stopPropagation()
    this._wsSwitcherOpen = !this._wsSwitcherOpen
  }

  private _setTheme(theme: Theme): void {
    this._theme = theme
    setTheme(theme)
  }

  private _icon(name: string): TemplateResult {
    const icons: Record<string, TemplateResult> = {
      grid: html`<svg viewBox="0 0 24 24"><rect x="3" y="3" width="7" height="7" rx="1"/><rect x="14" y="3" width="7" height="7" rx="1"/><rect x="3" y="14" width="7" height="7" rx="1"/><rect x="14" y="14" width="7" height="7" rx="1"/></svg>`,
      board: html`<svg viewBox="0 0 24 24"><rect x="3" y="4" width="4" height="16" rx="1"/><rect x="10" y="4" width="4" height="11" rx="1"/><rect x="17" y="4" width="4" height="14" rx="1"/></svg>`,
      bolt: html`<svg viewBox="0 0 24 24"><path d="M13 2 3 14h7l-1 8 10-12h-7z"/></svg>`,
      layers: html`<svg viewBox="0 0 24 24"><path d="M12 3 2 8l10 5 10-5z"/><path d="M2 13l10 5 10-5"/></svg>`,
      roadmap: html`<svg viewBox="0 0 24 24"><path d="M9 6 3 4v14l6 2 6-2 6 2V6l-6-2-6 2z"/><path d="M9 6v14M15 4v14"/></svg>`,
      columns: html`<svg viewBox="0 0 24 24"><rect x="3" y="4" width="5" height="16" rx="1"/><rect x="10" y="4" width="5" height="16" rx="1"/><rect x="17" y="4" width="4" height="16" rx="1"/></svg>`,
      stack: html`<svg viewBox="0 0 24 24"><path d="M3 7l9-4 9 4-9 4-9-4z"/><path d="M3 12l9 4 9-4M3 17l9 4 9-4"/></svg>`,
      users: html`<svg viewBox="0 0 24 24"><circle cx="12" cy="8" r="4"/><path d="M4 21c0-4 4-6 8-6s8 2 8 6"/></svg>`,
      deploy: html`<svg viewBox="0 0 24 24"><path d="M4 12h16M4 12l4-4M4 12l4 4"/><circle cx="19" cy="12" r="2"/></svg>`,
      pulse: html`<svg viewBox="0 0 24 24"><path d="M3 12h4l3 8 4-16 3 8h4"/></svg>`,
      shield: html`<svg viewBox="0 0 24 24"><path d="M12 3l7 3v6c0 5-3.5 8-7 9-3.5-1-7-4-7-9V6l7-3z"/><path d="M9 12l2 2 4-4"/></svg>`,
      book: html`<svg viewBox="0 0 24 24"><path d="M4 5a2 2 0 0 1 2-2h13v15H6a2 2 0 0 0-2 2z"/><path d="M4 20a2 2 0 0 0 2 2h13v-4"/></svg>`,
    }
    return icons[name] ?? html`<svg viewBox="0 0 24 24"><circle cx="12" cy="12" r="3"/></svg>`
  }

  private _select(path: Route): void {
    this.dispatchEvent(new CustomEvent('kb-nav-select', { detail: { path }, bubbles: true, composed: true }))
  }

  render(): TemplateResult {
    return html`
      <a class="brand" href="/web/" @click=${(e: Event) => { e.preventDefault(); this._select('/') }}>
        <span class="mark" aria-hidden="true">
          <svg viewBox="0 0 128 128" fill="none" xmlns="http://www.w3.org/2000/svg">
            <defs>
              <linearGradient id="ukar-sb-edge" x1="16" y1="12" x2="112" y2="116" gradientUnits="userSpaceOnUse">
                <stop offset="0%" stop-color="#0EA5E9"/>
                <stop offset="50%" stop-color="#10B981"/>
                <stop offset="100%" stop-color="#F5B041"/>
              </linearGradient>
            </defs>
            <polygon points="64,6 114,35 114,93 64,122 14,93 14,35" fill="#0A1424" stroke="url(#ukar-sb-edge)" stroke-width="4" stroke-linejoin="round"/>
            <polygon points="64,22 98,42 98,86 64,106 30,86 30,42" fill="#0E1B31" stroke="#1E3354" stroke-width="1.5"/>
            <path d="M64 22 L64 56 M30 42 L50 56 M98 42 L78 56 M30 86 L50 76 M98 86 L78 76" stroke="#1E3354" stroke-width="2" stroke-linecap="round"/>
            <path d="M44 40 V68 C44 82 52 90 64 90 C76 90 84 82 84 68 V40" stroke="#F8FAFC" stroke-width="10" stroke-linecap="round"/>
            <path d="M58 50 L68 58 L58 66" stroke="#0EA5E9" stroke-width="4.5" stroke-linecap="round" stroke-linejoin="round"/>
            <path d="M52 100 H76" stroke="#E11D48" stroke-width="3.5" stroke-linecap="round"/>
            <circle cx="64" cy="22" r="5.5" fill="#F472B6" stroke="#0A1424" stroke-width="2"/>
            <circle cx="30" cy="42" r="5.5" fill="#0EA5E9" stroke="#0A1424" stroke-width="2"/>
            <circle cx="98" cy="42" r="5.5" fill="#F5B041" stroke="#0A1424" stroke-width="2"/>
            <circle cx="30" cy="86" r="5.5" fill="#10B981" stroke="#0A1424" stroke-width="2"/>
            <circle cx="98" cy="86" r="5.5" fill="#E11D48" stroke="#0A1424" stroke-width="2"/>
          </svg>
        </span><b>Ukar</b><span>· console</span>
      </a>
      <div class="ws" @click=${(e: Event) => this._toggleWsSwitcher(e)}>
        <div class="lbl">Active workspace</div>
        <div class="val">
          <span class="dot ${this.workspace ? 'on' : 'idle'}"></span>
          ${this.workspace || '—'}
          <span class="caret ${this._wsSwitcherOpen ? 'open' : ''}">⌄</span>
        </div>
        <kb-workspace-switcher
          .open=${this._wsSwitcherOpen}
          @close=${() => { this._wsSwitcherOpen = false }}
        ></kb-workspace-switcher>
      </div>
      <nav>
        ${NAV_SECTIONS.map(
          sec => html`
            <div class="nav-sec">${sec.label}</div>
            ${routesBySection(sec.id).map(r => {
              const badge = this.badges[r.path]
              return html`
                <button
                  class="nav-item ${this.activeRoute === r.path ? 'on' : ''}"
                  @click=${() => this._select(r.path)}
                >
                  ${this._icon(r.icon)}
                  ${r.label}
                  ${badge ? html`<span class="badge ${badge.live ? 'live' : ''}">${badge.text}</span>` : ''}
                </button>
              `
            })}
          `,
        )}
        <div class="nav-sec">Guides</div>
        ${GUIDE_LINKS.map(
          g => html`
            <a
              class="nav-item"
              href=${g.href}
              target="_blank"
              rel="noopener noreferrer"
              title=${g.sub}
              aria-label="${g.label}, opens in a new tab"
            >
              ${this._icon('book')}
              ${g.label}
              <span class="ext" aria-hidden="true">↗</span>
            </a>
          `,
        )}
      </nav>
      <div class="side-foot">
        <div class="theme-group" role="group" aria-label="Theme">
          <button
            class="theme-btn ${this._theme === 'light' ? 'on' : ''}"
            aria-label="Light theme" aria-pressed=${this._theme === 'light'}
            @click=${() => this._setTheme('light')}
          >
            <svg viewBox="0 0 24 24"><circle cx="12" cy="12" r="4"/><path d="M12 2v2M12 20v2M4.2 4.2l1.4 1.4M18.4 18.4l1.4 1.4M2 12h2M20 12h2M4.2 19.8l1.4-1.4M18.4 5.6l1.4-1.4"/></svg>
          </button>
          <button
            class="theme-btn ${this._theme === 'dark' ? 'on' : ''}"
            aria-label="Dark theme" aria-pressed=${this._theme === 'dark'}
            @click=${() => this._setTheme('dark')}
          >
            <svg viewBox="0 0 24 24"><path d="M21 12.8A9 9 0 1 1 11.2 3 7 7 0 0 0 21 12.8z"/></svg>
          </button>
          <button
            class="theme-btn ${this._theme === 'system' ? 'on' : ''}"
            aria-label="System theme" aria-pressed=${this._theme === 'system'}
            @click=${() => this._setTheme('system')}
          >
            <svg viewBox="0 0 24 24"><rect x="3" y="4" width="18" height="13" rx="2"/><path d="M8 21h8M12 17v4"/></svg>
          </button>
        </div>
        <div class="core-stat"><span class="dot on"></span>ukar-core · ${this.coreEndpoint}</div>
        ${this.a2aStatus
          ? html`<div class="core-stat"><span class="dot on"></span>A2A · ${this.a2aStatus}</div>`
          : ''}
      </div>
    `
  }
}

declare global {
  interface HTMLElementTagNameMap {
    'kb-nav-sidebar': KbNavSidebar
  }
}
