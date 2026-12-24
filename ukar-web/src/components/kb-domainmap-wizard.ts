import { LitElement, html, css, type TemplateResult } from 'lit'
import { customElement, state } from 'lit/decorators.js'
import { sharedStyles } from '../styles/shared'
import { ApiError } from '../api/client'
import {
  suggestRoots, addRoot, removeRoot,
  startAnalyzeAll, analyzeAllStatus, startRagIndex, ragIndexStatus,
  type SuggestRoot, type AdvisoryItem, type Advisory, type RegisteredRoot,
  type AnalyzeTargetStatus, type RagIndexStatusResp,
} from '../api/domainmap-wizard'

type Phase = 'detecting' | 'review' | 'analyzing' | 'done' | 'error'
interface LocalRoot extends SuggestRoot { on: boolean; edit?: boolean }

const LANG_COLOR: Record<string, string> = {
  go: '#4cc3c7', typescript: '#6ea8fe', javascript: '#e5b765', kotlin: '#e0a458', rust: '#e5736b', java: '#e07a5f', python: '#5ea8e0',
}
const langColor = (l: string) => LANG_COLOR[l] ?? '#7f8792'
function slug(p: string): string {
  const s = p.replace(/\//g, '-').replace(/[^A-Za-z0-9._-]/g, '-').replace(/-+/g, '-').replace(/^[-.]+|[-.]+$/g, '')
  return s || 'root'
}

/**
 * Assisted guide to generate a domain map (CD-WEB-DOMAINMAP-WIZARD). Deterministic
 * detection is the backbone (domainmap.suggest-roots); the AI advisory only
 * annotates; the human confirms before anything is applied. On completion emits
 * a `done` event so the host (view-codebase) reloads the graph; `close` cancels.
 */
@customElement('kb-domainmap-wizard')
export class KbDomainMapWizard extends LitElement {
  static styles = [
    sharedStyles,
    css`
      :host { position: absolute; inset: 0; z-index: 20; display: block; }
      .scrim { position: absolute; inset: 0; background: rgba(4,5,7,.72); backdrop-filter: blur(2px); }
      .panel { position: absolute; inset: 4% 50% auto 50%; transform: translateX(-50%); width: min(720px, 92vw);
        max-height: 90%; overflow: auto; background: var(--panel,#0d0f13); border: 1px solid var(--border,#2a2e35);
        border-radius: 14px; padding: 20px; box-shadow: 0 20px 60px rgba(0,0,0,.5); }
      .head { display: flex; align-items: center; justify-content: space-between; gap: 10px; }
      .head h2 { font-family: var(--font-display,sans-serif); font-size: 17px; margin: 0; }
      .head .x { background: none; border: 0; color: var(--text-muted,#868d97); font-size: 18px; cursor: pointer; }
      .sub { color: var(--text-muted,#868d97); font-size: 12.5px; margin: 3px 0 16px; }
      .center { text-align: center; padding: 34px 10px; display: flex; flex-direction: column; gap: 13px; align-items: center; }
      .spin { width: 32px; height: 32px; border: 3px solid var(--border,#2a2e35); border-top-color: var(--accent,#35c48a); border-radius: 50%; animation: s .8s linear infinite; }
      @keyframes s { to { transform: rotate(360deg); } }
      .big { font-family: var(--font-display,sans-serif); font-weight: 700; font-size: 16px; }
      .muted { color: var(--text-muted,#868d97); font-size: 12.5px; max-width: 52ch; }
      .sect { font-family: var(--font-mono,monospace); font-size: 10px; letter-spacing: 1px; text-transform: uppercase; color: var(--text-muted,#868d97); margin: 18px 0 9px; }
      .roots { display: flex; flex-direction: column; gap: 8px; }
      .root { display: grid; grid-template-columns: 20px 1fr auto; gap: 11px; align-items: center; padding: 11px 13px; border: 1px solid var(--border,#2a2e35); border-radius: 10px; background: var(--bg-elev,#121519); }
      .root.off { opacity: .45; }
      .chk { width: 17px; height: 17px; border-radius: 5px; border: 1.5px solid var(--border,#2a2e35); cursor: pointer; display: grid; place-items: center; color: #07080a; font-size: 11px; }
      .chk.on { background: var(--accent,#35c48a); border-color: var(--accent,#35c48a); }
      .rpath { font-family: var(--font-mono,monospace); font-size: 13px; color: var(--text,#e7e8ec); word-break: break-all; }
      .rmeta { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; margin-top: 4px; }
      .lang { font-family: var(--font-mono,monospace); font-size: 10px; text-transform: uppercase; padding: 1px 7px; border-radius: 5px; display: inline-flex; gap: 5px; align-items: center; }
      .lang .d { width: 7px; height: 7px; border-radius: 50%; }
      .reason { font-family: var(--font-mono,monospace); font-size: 11px; color: var(--text-muted,#868d97); }
      .conf { font-family: var(--font-mono,monospace); font-size: 10px; color: var(--text-muted,#868d97); display: flex; gap: 5px; align-items: center; }
      .conf .bar { width: 40px; height: 4px; border-radius: 3px; background: var(--border,#2a2e35); overflow: hidden; }
      .conf .bar i { display: block; height: 100%; background: var(--accent,#35c48a); }
      .rx { background: none; border: 0; color: var(--text-muted,#868d97); cursor: pointer; font-size: 14px; }
      .rx:hover { color: #e5564b; }
      .edit { font-family: var(--font-mono,monospace); font-size: 12px; background: var(--bg,#07080a); border: 1px solid var(--accent,#35c48a); color: var(--text,#e7e8ec); border-radius: 6px; padding: 5px 8px; width: 100%; }
      .add { font-family: var(--font-mono,monospace); font-size: 12px; color: var(--accent,#35c48a); background: none; border: 1px dashed var(--border,#2a2e35); border-radius: 9px; padding: 9px; cursor: pointer; width: 100%; margin-top: 8px; }
      .adv { border: 1px solid #b78cf0; background: rgba(183,140,240,.12); border-radius: 11px; padding: 12px 14px; display: flex; gap: 11px; margin-bottom: 8px; }
      .adv .ic { width: 23px; height: 23px; border-radius: 7px; background: #b78cf0; color: #07080a; display: grid; place-items: center; font-size: 12px; flex: none; }
      .adv .tag { font-family: var(--font-mono,monospace); font-size: 9.5px; letter-spacing: 1px; text-transform: uppercase; color: #b78cf0; }
      .adv .txt { font-size: 12.5px; color: var(--text-secondary,#cfd3d9); margin: 3px 0 9px; line-height: 1.5; }
      .adv .acts { display: flex; gap: 7px; }
      .reg { font-family: var(--font-mono,monospace); font-size: 12px; display: flex; justify-content: space-between; align-items: center; padding: 7px 11px; border: 1px solid var(--border-dim,#1c1f24); border-radius: 8px; color: var(--text-secondary,#cfd3d9); }
      .reg .r { font-size: 10px; color: var(--accent,#35c48a); }
      .btn { font-family: var(--font-body,sans-serif); font-size: 13px; border-radius: 9px; padding: 8px 15px; cursor: pointer; border: 1px solid var(--border,#2a2e35); background: var(--bg-elev,#121519); color: var(--text-secondary,#cfd3d9); }
      .btn:hover { border-color: var(--accent,#35c48a); color: var(--text,#e7e8ec); }
      .btn.primary { background: var(--accent,#35c48a); color: #07080a; border-color: var(--accent,#35c48a); font-weight: 600; }
      .btn:disabled { opacity: .45; cursor: default; }
      .footer { display: flex; align-items: center; justify-content: space-between; gap: 12px; margin-top: 18px; flex-wrap: wrap; }
      .note { font-family: var(--font-mono,monospace); font-size: 11px; color: var(--text-muted,#868d97); }
      .warn { color: #e5b765; }
      .prog { display: flex; flex-direction: column; gap: 10px; }
      .prow { display: grid; grid-template-columns: 1fr auto; gap: 10px; align-items: center; font-family: var(--font-mono,monospace); font-size: 12px; }
      .prow .st { color: var(--text-muted,#868d97); font-size: 11px; display: flex; gap: 6px; align-items: center; }
      .dot { width: 8px; height: 8px; border-radius: 50%; }
      .ok { background: var(--accent,#35c48a); } .run { background: #e5b765; } .idle { background: var(--border,#2a2e35); } .err { background: #e5564b; }
      .errbox { color: #e5564b; font-size: 12.5px; font-family: var(--font-mono,monospace); }
    `,
  ]

  @state() private _phase: Phase = 'detecting'
  @state() private _error = ''
  @state() private _roots: LocalRoot[] = []
  @state() private _registered: RegisteredRoot[] = []
  @state() private _advisory: Advisory = { available: false }
  @state() private _advDone = new Set<string>()
  @state() private _jobRunning = false
  @state() private _analyzeTargets: AnalyzeTargetStatus[] = []
  @state() private _rag?: RagIndexStatusResp
  @state() private _stage: 'roots' | 'analyze' | 'index' = 'roots'
  @state() private _addErrors: string[] = []
  private _cancelled = false

  connectedCallback(): void { super.connectedCallback(); void this._detect() }
  disconnectedCallback(): void { super.disconnectedCallback(); this._cancelled = true }

  private _close(): void { this.dispatchEvent(new CustomEvent('close', { bubbles: true, composed: true })) }
  private _finish(): void { this.dispatchEvent(new CustomEvent('done', { bubbles: true, composed: true })) }

  private async _detect(): Promise<void> {
    this._phase = 'detecting'; this._error = ''; this._advDone = new Set(); this._addErrors = []
    try {
      const resp = await suggestRoots()
      if (this._cancelled) return
      this._roots = (resp.suggestions ?? []).filter(s => !s.registered).map(s => ({ ...s, on: true }))
      this._registered = resp.registered ?? []
      this._advisory = resp.advisory ?? { available: false }
      // Concurrency guard: is an analyze-all batch already running for this ws?
      try {
        const st = await analyzeAllStatus('')
        this._jobRunning = st.status === 'running'
      } catch (e) {
        if (!(e instanceof ApiError && e.status === 404)) { /* ignore: no job yet */ }
        this._jobRunning = false
      }
      this._phase = 'review'
    } catch (e) {
      this._error = e instanceof Error ? e.message : 'failed to detect project layout'
      this._phase = 'error'
    }
  }

  private _toggle(i: number): void { this._roots[i].on = !this._roots[i].on; this.requestUpdate() }
  private _remove(i: number): void { this._roots.splice(i, 1); this.requestUpdate() }
  private _addManual(): void {
    this._roots = [...this._roots, { path: '', name: '', language: 'go', reason: 'added manually', confidence: 1, registered: false, on: true, edit: true }]
  }
  private _editPath(i: number, v: string): void { this._roots[i].path = v }
  private _editLang(i: number, v: string): void { this._roots[i].language = v; this.requestUpdate() }

  private _advKey(a: AdvisoryItem): string { return a.kind + ':' + a.path }
  private _advAccept(a: AdvisoryItem): void {
    if (a.kind === 'exclude') {
      const r = this._roots.find(x => x.path === a.path); if (r) r.on = false
    } else if (a.kind === 'add') {
      this._roots = [...this._roots, { path: a.path, name: a.name || slug(a.path), language: a.language || '', reason: 'AI: ' + a.message, confidence: 0.7, registered: false, on: true }]
    }
    this._advDone = new Set(this._advDone).add(this._advKey(a)); this.requestUpdate()
  }
  private _advIgnore(a: AdvisoryItem): void { this._advDone = new Set(this._advDone).add(this._advKey(a)); this.requestUpdate() }

  private async _unregister(name: string): Promise<void> {
    try { await removeRoot(name); this._registered = this._registered.filter(r => r.name !== name) } catch { /* surfaced on next detect */ }
  }

  private _activeCount(): number { return this._roots.filter(r => r.on && r.path.trim()).length }
  // Analyzing resolves targets from REGISTERED roots, so a workspace whose
  // roots are already registered (but not yet analyzed) must still be able to
  // run — otherwise the empty-state that sent the user here is a dead end.
  private _canAnalyze(): boolean { return this._activeCount() > 0 || this._registered.length > 0 }

  private async _analyze(): Promise<void> {
    this._phase = 'analyzing'; this._stage = 'roots'; this._addErrors = []; this._analyzeTargets = []; this._rag = undefined
    // 1) Apply confirmed roots (registered ones already exist and are skipped).
    for (const r of this._roots) {
      if (!r.on || !r.path.trim()) continue
      const name = r.name.trim() || slug(r.path)
      try { await addRoot(name, r.path.trim(), r.language) }
      catch (e) {
        const msg = e instanceof ApiError ? `${r.path}: ${typeof e.body === 'object' && e.body && 'error' in e.body ? (e.body as { error: string }).error : e.status}` : `${r.path}: failed`
        this._addErrors = [...this._addErrors, msg]
      }
      if (this._cancelled) return
    }
    // 2) Analyze all registered roots.
    this._stage = 'analyze'
    try {
      const started = await startAnalyzeAll()
      await this._poll(async () => {
        const st = await analyzeAllStatus(started.job_id)
        this._analyzeTargets = st.results ?? []
        return st.status === 'done'
      })
    } catch (e) {
      this._error = e instanceof Error ? e.message : 'analysis failed'; this._phase = 'error'; return
    }
    if (this._cancelled) return
    // 3) Embed into RAG.
    this._stage = 'index'
    try {
      const started = await startRagIndex()
      await this._poll(async () => {
        const st = await ragIndexStatus(started.job_id)
        this._rag = st
        if (st.status === 'failed') throw new Error('RAG indexing failed' + (st.error ? `: ${st.error}` : ''))
        return st.status === 'done'
      })
    } catch (e) {
      // Indexing is the last step; an error here still leaves the graph
      // analyzed, so finish but note it rather than failing the whole run.
      this._addErrors = [...this._addErrors, 'RAG indexing: ' + (e instanceof Error ? e.message : 'failed')]
    }
    if (this._cancelled) return
    this._phase = 'done'
  }

  // _poll runs check() every ~1.2s, single-flight, until it returns true or the
  // component is cancelled. A thrown ApiError is treated as transient (network
  // blip) and polling continues; any other thrown error is a terminal failure
  // (e.g. a "failed" job status) and aborts. Exhausting the cap is itself a
  // failure — it must never fall through to a success screen.
  private async _poll(check: () => Promise<boolean>): Promise<void> {
    for (let i = 0; i < 300 && !this._cancelled; i++) {
      try {
        if (await check()) return
      } catch (e) {
        if (!(e instanceof ApiError)) throw e
        /* transient; keep polling */
      }
      await new Promise(res => setTimeout(res, 1200))
    }
    if (!this._cancelled) throw new Error('timed out waiting for job')
  }

  // ---- render ----
  render(): TemplateResult {
    return html`<div class="scrim" @click=${() => (this._phase === 'review' || this._phase === 'error') && this._close()}></div>
      <div class="panel">
        <div class="head"><h2>Generate domain map</h2><button class="x" title="close" @click=${() => this._close()}>✕</button></div>
        <div class="sub">Detect project layout, confirm roots, and let Ukar index the graph.</div>
        ${this._renderPhase()}
      </div>`
  }

  private _renderPhase(): TemplateResult {
    switch (this._phase) {
      case 'detecting': return html`<div class="center"><div class="spin"></div><div class="big">Detecting project layout…</div><div class="muted">Scanning manifests (go.mod, package.json, build.gradle, Cargo.toml, pom.xml, pyproject.toml) and consulting local AI for ambiguous cases.</div></div>`
      case 'review': return this._renderReview()
      case 'analyzing': return this._renderAnalyzing()
      case 'done': return this._renderDone()
      case 'error': return html`<div class="center"><div class="big">Could not detect layout</div><div class="errbox">${this._error}</div><button class="btn" @click=${() => this._detect()}>Try again</button></div>`
    }
  }

  private _langBadge(l: string): TemplateResult {
    return html`<span class="lang" style="color:${langColor(l)};border:1px solid ${langColor(l)}"><span class="d" style="background:${langColor(l)}"></span>${l || '—'}</span>`
  }

  private _renderReview(): TemplateResult {
    const adv = (this._advisory.items ?? []).filter(a => !this._advDone.has(this._advKey(a)))
    const n = this._activeCount()
    return html`
      <div class="sect">Confirm or add roots</div>
      <div class="roots">
        ${this._roots.map((r, i) => html`
          <div class="root ${r.on ? '' : 'off'}">
            <div class="chk ${r.on ? 'on' : ''}" @click=${() => this._toggle(i)}>${r.on ? '✓' : ''}</div>
            <div>
              ${r.edit
                ? html`<input class="edit" .value=${r.path} placeholder="relative path (e.g. services/api)" @input=${(e: InputEvent) => this._editPath(i, (e.target as HTMLInputElement).value)}>`
                : html`<div class="rpath">${r.path || '—'}</div>`}
              <div class="rmeta">
                ${r.edit
                  ? html`<select class="edit" style="width:auto" @change=${(e: Event) => this._editLang(i, (e.target as HTMLSelectElement).value)}>
                      ${['go', 'typescript', 'javascript', 'kotlin', 'rust', 'java', 'python'].map(l => html`<option value=${l} ?selected=${l === r.language}>${l}</option>`)}
                    </select>`
                  : this._langBadge(r.language)}
                <span class="reason">${r.reason}</span>
                <span class="conf"><span class="bar"><i style="width:${Math.round(r.confidence * 100)}%"></i></span>${Math.round(r.confidence * 100)}%</span>
              </div>
            </div>
            <button class="rx" title="remove" @click=${() => this._remove(i)}>✕</button>
          </div>`)}
      </div>
      <button class="add" @click=${() => this._addManual()}>+ add root manually</button>

      ${adv.length ? html`<div class="sect">AI suggestions (you decide)</div>
        ${adv.map(a => html`<div class="adv">
          <div class="ic">✦</div>
          <div style="flex:1;min-width:0">
            <div class="tag">AI · ${a.kind}</div>
            <div class="txt">${a.message}${a.path ? html` <code>${a.path}</code>` : ''}</div>
            <div class="acts">
              <button class="btn primary" style="padding:5px 11px;font-size:12px" @click=${() => this._advAccept(a)}>${a.kind === 'exclude' ? 'Remove' : a.kind === 'add' ? 'Add' : 'OK'}</button>
              <button class="btn" style="padding:5px 11px;font-size:12px" @click=${() => this._advIgnore(a)}>Ignore</button>
            </div>
          </div></div>`)}` : ''}
      ${!this._advisory.available && this._advisory.reason ? html`<div class="note" style="margin-top:8px">AI advisory unavailable — ${this._advisory.reason}</div>` : ''}

      ${this._registered.length ? html`<div class="sect">Already registered</div>
        <div class="roots">${this._registered.map(r => html`<div class="reg"><span>${r.path} <span class="r">registered</span></span><button class="rx" title="remove" @click=${() => this._unregister(r.name)}>✕</button></div>`)}</div>` : ''}

      <div class="footer">
        <div class="note">${n} new${this._registered.length ? ` · ${this._registered.length} already registered` : ''}${this._jobRunning ? html` · <span class="warn">analysis in progress</span>` : ''}</div>
        <div style="display:flex;gap:8px">
          <button class="btn" @click=${() => this._close()}>Cancel</button>
          <button class="btn primary" ?disabled=${!this._canAnalyze() || this._jobRunning} @click=${() => this._analyze()}>Analyze (${n + this._registered.length})</button>
        </div>
      </div>`
  }

  private _renderAnalyzing(): TemplateResult {
    const stageLabel = this._stage === 'roots' ? 'registering roots…' : this._stage === 'analyze' ? 'extracting entities…' : 'generating embeddings…'
    return html`
      <div class="big" style="margin-bottom:4px">Analyzing…</div>
      <div class="sub" style="margin:0 0 14px">${stageLabel}</div>
      <div class="prog">
        ${this._analyzeTargets.map(t => html`<div class="prow">
          <span>${this._langBadge(t.language || '')} ${t.path}</span>
          <span class="st"><span class="dot ${t.status === 'done' ? 'ok' : t.status === 'error' ? 'err' : 'run'}"></span>${t.status === 'done' ? `ok · ${t.entity_count ?? 0} ent` : t.status === 'error' ? 'error' : t.status}</span>
        </div>`)}
        ${this._analyzeTargets.length === 0 ? html`<div class="note">preparing targets…</div>` : ''}
        ${this._stage === 'index' ? html`<div class="prow"><span>rag-index · embeddings</span>
          <span class="st"><span class="dot ${this._rag?.status === 'done' ? 'ok' : 'run'}"></span>${this._rag ? `${this._rag.indexed_count}/${this._rag.total}` : 'starting'}</span></div>` : ''}
      </div>
      ${this._addErrors.length ? html`<div class="sect">Warnings</div>${this._addErrors.map(e => html`<div class="note warn">${e}</div>`)}` : ''}`
  }

  private _renderDone(): TemplateResult {
    const totalEnt = this._analyzeTargets.reduce((s, t) => s + (t.entity_count ?? 0), 0)
    return html`<div class="center">
      <div class="big">Domain map generated</div>
      <div class="muted">${this._analyzeTargets.length} roots · <b style="color:var(--text,#e7e8ec)">${totalEnt}</b> entities${this._rag ? html` · <b style="color:var(--text,#e7e8ec)">${this._rag.indexed_count}</b> indexed` : ''}. The graph is ready.</div>
      ${this._addErrors.length ? html`<div style="width:100%">${this._addErrors.map(e => html`<div class="note warn">${e}</div>`)}</div>` : ''}
      <div style="display:flex;gap:8px">
        <button class="btn primary" @click=${() => this._finish()}>Open graph</button>
        <button class="btn" @click=${() => this._detect()}>Reconfigure</button>
      </div>
    </div>`
  }
}

declare global {
  interface HTMLElementTagNameMap { 'kb-domainmap-wizard': KbDomainMapWizard }
}
