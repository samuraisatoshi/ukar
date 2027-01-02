import { LitElement, html, css, type TemplateResult } from 'lit'
import { customElement, state } from 'lit/decorators.js'
import { sharedStyles } from '../styles/shared'
import '../components/kb-lander-panel'
import {
  ApiError,
  GovernanceAPI,
  apiKeyStatus,
  buildDecisionTrailFilename,
  defaultWorkspaceId,
  downloadTsvFile,
  parseScopeCsv,
  previewTsvLines,
  resolveScopedWorkspaces,
  shortSha,
  type ApiKeyRecord,
  type AttemptRecordResult,
  type CompactResumePacket,
  type DecisionTrailReport,
  type IssuedApiKeyResponse,
  type StackEvaluation,
} from '../api/index'

function formatError(err: unknown): string {
  if (err instanceof ApiError) {
    const body = err.body
    if (body && typeof body === 'object' && 'error' in body && typeof (body as { error: unknown }).error === 'string') {
      return `HTTP ${err.status}: ${(body as { error: string }).error}`
    }
    return `HTTP ${err.status}: ${err.message}`
  }
  return err instanceof Error ? err.message : 'Request failed'
}

function formatDate(iso?: string): string {
  if (!iso) return '—'
  const ms = Date.parse(iso)
  if (Number.isNaN(ms)) return iso
  return new Date(ms).toISOString().slice(0, 10)
}

@customElement('view-governance')
export class ViewGovernance extends LitElement {
  static styles = [
    sharedStyles,
    css`
      :host { display: block; }
      .grid {
        display: grid;
        grid-template-columns: repeat(2, minmax(0, 1fr));
        gap: var(--sp-5, 20px);
        align-items: start;
      }
      @media (max-width: 1040px) {
        .grid { grid-template-columns: 1fr; }
      }
      .body {
        padding: var(--sp-4, 16px);
        display: flex;
        flex-direction: column;
        gap: var(--sp-3, 12px);
      }
      .form-grid {
        display: grid;
        grid-template-columns: repeat(2, minmax(0, 1fr));
        gap: var(--sp-2, 8px);
      }
      .form-row {
        display: flex;
        flex-wrap: wrap;
        gap: var(--sp-2, 8px);
        align-items: end;
      }
      label.field {
        display: flex;
        flex-direction: column;
        gap: 4px;
        font-family: var(--font-mono);
        font-size: 10.5px;
        color: var(--text-muted);
        text-transform: uppercase;
        letter-spacing: 0.06em;
        flex: 1 1 140px;
      }
      input, textarea {
        background: var(--bg-base);
        border: 1px solid var(--border);
        border-radius: var(--radius-sm, 6px);
        color: var(--text-primary);
        padding: 6px 9px;
        font-family: var(--font-mono);
        font-size: 12px;
        width: 100%;
        box-sizing: border-box;
      }
      textarea { min-height: 54px; resize: vertical; }
      button.btn {
        background: var(--accent);
        color: #061018;
        border: 0;
        border-radius: var(--radius-sm, 6px);
        padding: 6px 12px;
        font-family: var(--font-mono);
        font-size: 11.5px;
        font-weight: 600;
        cursor: pointer;
        white-space: nowrap;
      }
      button.btn:disabled { opacity: 0.55; cursor: not-allowed; }
      button.btn-ghost {
        background: transparent;
        color: var(--text-secondary);
        border: 1px solid var(--border);
        border-radius: var(--radius-sm, 6px);
        padding: 5px 10px;
        font-family: var(--font-mono);
        font-size: 11px;
        cursor: pointer;
      }
      button.btn-ghost:disabled { opacity: 0.45; cursor: not-allowed; }
      button.btn-danger {
        background: transparent;
        color: var(--crit, #e5564b);
        border: 1px solid color-mix(in srgb, var(--crit, #e5564b) 45%, transparent);
        border-radius: var(--radius-sm, 6px);
        padding: 3px 8px;
        font-family: var(--font-mono);
        font-size: 10.5px;
        cursor: pointer;
      }
      button.btn-danger:disabled { opacity: 0.4; cursor: not-allowed; }
      .pill {
        display: inline-flex;
        align-items: center;
        padding: 2px 8px;
        border-radius: 20px;
        font-family: var(--font-mono);
        font-size: 10.5px;
        font-weight: 600;
        text-transform: uppercase;
        letter-spacing: 0.04em;
      }
      .pill.ok { color: var(--good, #35c48a); border: 1px solid color-mix(in srgb, var(--good, #35c48a) 45%, transparent); }
      .pill.warn { color: var(--warn, #f5b041); border: 1px solid color-mix(in srgb, var(--warn, #f5b041) 45%, transparent); }
      .pill.bad { color: var(--crit, #e5564b); border: 1px solid color-mix(in srgb, var(--crit, #e5564b) 45%, transparent); }
      .pill.muted { color: var(--text-muted); border: 1px solid var(--border); }
      .chip {
        display: inline-block;
        font-family: var(--font-mono);
        font-size: 10px;
        padding: 1px 6px;
        border-radius: 4px;
        background: var(--bg-raised);
        color: var(--text-secondary);
        margin: 1px 3px 1px 0;
      }
      .secret-box {
        border: 1px solid color-mix(in srgb, var(--warn, #f5b041) 60%, transparent);
        background: color-mix(in srgb, var(--warn, #f5b041) 8%, transparent);
        border-radius: var(--radius-md, 8px);
        padding: var(--sp-3, 12px);
        display: flex;
        flex-direction: column;
        gap: 6px;
      }
      .secret-box code {
        font-family: var(--font-mono);
        font-size: 11.5px;
        word-break: break-all;
        color: var(--text-primary);
      }
      .msg-err {
        font-family: var(--font-mono);
        font-size: 11.5px;
        color: var(--crit, #e5564b);
        padding: 6px 10px;
        border: 1px solid color-mix(in srgb, var(--crit, #e5564b) 40%, transparent);
        border-radius: var(--radius-sm, 6px);
      }
      .msg-warn {
        font-family: var(--font-mono);
        font-size: 11.5px;
        color: var(--warn, #f5b041);
        padding: 6px 10px;
        border: 1px solid color-mix(in srgb, var(--warn, #f5b041) 45%, transparent);
        border-radius: var(--radius-sm, 6px);
      }
      .msg-info {
        font-family: var(--font-mono);
        font-size: 11.5px;
        color: var(--text-muted);
      }
      .list { display: flex; flex-direction: column; }
      .row {
        display: flex;
        align-items: center;
        gap: var(--sp-2, 8px);
        padding: 8px 0;
        border-bottom: 1px solid var(--border-dim);
        font-size: 12px;
      }
      .row:last-child { border-bottom: 0; }
      .row-main { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 3px; }
      .mono { font-family: var(--font-mono); }
      .sub { font-size: 11px; color: var(--text-muted); font-family: var(--font-mono); }
      .subj { color: var(--text-primary); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
      pre.box {
        margin: 0;
        padding: var(--sp-3, 12px);
        background: var(--bg-base);
        border: 1px solid var(--border);
        border-radius: var(--radius-sm, 6px);
        font-family: var(--font-mono);
        font-size: 11px;
        line-height: 1.45;
        overflow-x: auto;
        white-space: pre-wrap;
        word-break: break-word;
        max-height: 220px;
        color: var(--text-secondary);
      }
      .dead-end {
        border: 1px solid color-mix(in srgb, var(--crit, #e5564b) 35%, transparent);
        border-radius: var(--radius-sm, 6px);
        padding: 6px 10px;
        font-family: var(--font-mono);
        font-size: 11px;
      }
      details summary {
        cursor: pointer;
        font-family: var(--font-mono);
        font-size: 11.5px;
        color: var(--text-secondary);
        user-select: none;
      }
      .kv { display: flex; flex-wrap: wrap; gap: var(--sp-3, 12px); align-items: center; }
      .copy-note { font-family: var(--font-mono); font-size: 10.5px; color: var(--good, #35c48a); }
    `,
  ]

  // Panel 1: Scoped MCP API Keys
  @state() private _keys: ApiKeyRecord[] = []
  @state() private _keysLoading = true
  @state() private _keysError = ''
  @state() private _keyName = ''
  @state() private _keyWorkspaces = ''
  @state() private _keyProfiles = 'core'
  @state() private _keyTtlDays = '90'
  @state() private _creatingKey = false
  @state() private _issuedKey: IssuedApiKeyResponse | null = null
  @state() private _copiedKey = false
  @state() private _revokingKeyId = ''

  // Panel 2: Author != Judge Stack Verify
  @state() private _stackBase = 'HEAD~5'
  @state() private _stackHead = 'HEAD'
  @state() private _stackLoading = false
  @state() private _stackError = ''
  @state() private _stackResult: StackEvaluation | null = null

  // Panel 3: Decision Trail TSV Export
  @state() private _trailSessionId = ''
  @state() private _trailLoading = false
  @state() private _trailError = ''
  @state() private _trailResult: DecisionTrailReport | null = null

  // Panel 4: Anti-Loop & Compact Resume
  @state() private _resumeCardId = ''
  @state() private _resumeSessionId = ''
  @state() private _resumeMaxTokens = '400'
  @state() private _resumeLoading = true
  @state() private _resumeError = ''
  @state() private _resumeResult: CompactResumePacket | null = null
  @state() private _copiedResume = false
  @state() private _attemptCardId = ''
  @state() private _attemptApproach = ''
  @state() private _attemptErrorSummary = ''
  @state() private _attemptSubmitting = false
  @state() private _attemptResult: AttemptRecordResult | null = null
  @state() private _attemptError = ''

  private get _workspaceId(): string {
    return defaultWorkspaceId() ?? 'ukar'
  }

  connectedCallback(): void {
    super.connectedCallback()
    this._keyWorkspaces = this._workspaceId
    void this._loadKeys()
    void this._loadResume()
  }

  private async _loadKeys(): Promise<void> {
    this._keysLoading = true
    this._keysError = ''
    try {
      this._keys = await GovernanceAPI.listApiKeys()
    } catch (err) {
      this._keysError = formatError(err)
    } finally {
      this._keysLoading = false
    }
  }

  private async _createKey(e: Event): Promise<void> {
    e.preventDefault()
    const name = this._keyName.trim()
    if (!name) {
      this._keysError = 'Key name is required.'
      return
    }
    this._creatingKey = true
    this._keysError = ''
    this._copiedKey = false
    try {
      const ttl = Number.parseInt(this._keyTtlDays, 10)
      const issued = await GovernanceAPI.createApiKey({
        name,
        allowed_workspaces: resolveScopedWorkspaces(this._keyWorkspaces, this._workspaceId),
        allowed_profiles: parseScopeCsv(this._keyProfiles),
        ttl_days: Number.isFinite(ttl) && ttl > 0 ? ttl : 90,
      })
      this._issuedKey = issued
      this._keyName = ''
      await this._loadKeys()
    } catch (err) {
      this._keysError = formatError(err)
    } finally {
      this._creatingKey = false
    }
  }

  private async _revokeKey(id: string): Promise<void> {
    if (this._revokingKeyId === id) return
    this._revokingKeyId = id
    this._keysError = ''
    try {
      await GovernanceAPI.revokeApiKey(id)
      await this._loadKeys()
    } catch (err) {
      this._keysError = formatError(err)
    } finally {
      this._revokingKeyId = ''
    }
  }

  private async _copyText(text: string, kind: 'key' | 'resume'): Promise<void> {
    try {
      await navigator.clipboard.writeText(text)
      if (kind === 'key') this._copiedKey = true
      else this._copiedResume = true
      window.setTimeout(() => {
        if (kind === 'key') this._copiedKey = false
        else this._copiedResume = false
      }, 2000)
    } catch {
      if (kind === 'key') this._keysError = 'Clipboard copy failed. Copy the key manually.'
      else this._resumeError = 'Clipboard copy failed. Copy the summary manually.'
    }
  }

  private async _verifyStack(e: Event): Promise<void> {
    e.preventDefault()
    const base = this._stackBase.trim()
    if (!base) {
      this._stackError = 'Base ref is required.'
      return
    }
    this._stackLoading = true
    this._stackError = ''
    try {
      this._stackResult = await GovernanceAPI.verifyStack({
        workspace_id: this._workspaceId,
        base,
        head: this._stackHead.trim() || 'HEAD',
      })
    } catch (err) {
      this._stackError = formatError(err)
      this._stackResult = null
    } finally {
      this._stackLoading = false
    }
  }

  private async _loadTrail(): Promise<DecisionTrailReport | null> {
    this._trailLoading = true
    this._trailError = ''
    try {
      const report = await GovernanceAPI.decisionTrailReport({
        workspace_id: this._workspaceId,
        session_id: this._trailSessionId.trim() || undefined,
      })
      this._trailResult = report
      return report
    } catch (err) {
      this._trailError = formatError(err)
      this._trailResult = null
      return null
    } finally {
      this._trailLoading = false
    }
  }

  private async _downloadTrail(): Promise<void> {
    const report = this._trailResult ?? (await this._loadTrail())
    if (!report) return
    const filename = buildDecisionTrailFilename(report.workspace_id || this._workspaceId, report.session_id)
    downloadTsvFile(report.tsv, filename)
  }

  private async _loadResume(): Promise<void> {
    this._resumeLoading = true
    this._resumeError = ''
    try {
      const parsed = Number.parseInt(this._resumeMaxTokens, 10)
      const maxTokens = Number.isFinite(parsed) && parsed > 0 ? Math.min(parsed, 400) : 400
      this._resumeResult = await GovernanceAPI.compactResume({
        workspace_id: this._workspaceId,
        session_id: this._resumeSessionId.trim() || undefined,
        card_id: this._resumeCardId.trim() || undefined,
        max_tokens: maxTokens,
      })
    } catch (err) {
      this._resumeError = formatError(err)
      this._resumeResult = null
    } finally {
      this._resumeLoading = false
    }
  }

  private async _submitAttempt(e: Event): Promise<void> {
    e.preventDefault()
    const approach = this._attemptApproach.trim()
    const errorSummary = this._attemptErrorSummary.trim()
    if (!approach || !errorSummary) {
      this._attemptError = 'Approach and error summary are required.'
      return
    }
    this._attemptSubmitting = true
    this._attemptError = ''
    this._attemptResult = null
    try {
      const cardId = this._attemptCardId.trim() || this._resumeCardId.trim() || undefined
      const res = await GovernanceAPI.recordFailedAttempt({
        workspace_id: this._workspaceId,
        session_id: this._resumeSessionId.trim() || undefined,
        card_id: cardId,
        approach,
        error_summary: errorSummary,
      })
      this._attemptResult = res
      this._attemptApproach = ''
      this._attemptErrorSummary = ''
      await this._loadResume()
    } catch (err) {
      this._attemptError = formatError(err)
    } finally {
      this._attemptSubmitting = false
    }
  }

  private _renderApiKeysPanel(): TemplateResult {
    return html`
      <div class="panel">
        <div class="panel-h">
          <h2>Scoped MCP API Keys</h2>
          <span class="count">${this._keys.length}</span>
        </div>
        <div class="body">
          ${this._issuedKey ? html`
            <div class="secret-box">
              <div class="kv">
                <span class="pill warn">Copy once</span>
                <span class="sub">This raw key is not stored and will not be shown again.</span>
              </div>
              <code>${this._issuedKey.key}</code>
              <div class="form-row">
                <button class="btn-ghost" type="button" @click=${() => this._copyText(this._issuedKey!.key, 'key')}>Copy Key</button>
                <button class="btn-ghost" type="button" @click=${() => { this._issuedKey = null }}>Dismiss</button>
                ${this._copiedKey ? html`<span class="copy-note">Copied</span>` : ''}
              </div>
            </div>
          ` : ''}

          <form @submit=${this._createKey} class="body" style="padding:0">
            <div class="form-grid">
              <label class="field">Name
                <input .value=${this._keyName} @input=${(e: Event) => { this._keyName = (e.target as HTMLInputElement).value }} placeholder="remote-agent" />
              </label>
              <label class="field">TTL (days)
                <input type="number" min="1" .value=${this._keyTtlDays} @input=${(e: Event) => { this._keyTtlDays = (e.target as HTMLInputElement).value }} />
              </label>
              <label class="field">Workspaces
                <input .value=${this._keyWorkspaces} @input=${(e: Event) => { this._keyWorkspaces = (e.target as HTMLInputElement).value }} placeholder="ukar" />
              </label>
              <label class="field">Profiles
                <input .value=${this._keyProfiles} @input=${(e: Event) => { this._keyProfiles = (e.target as HTMLInputElement).value }} placeholder="core, code" />
              </label>
            </div>
            <div class="form-row">
              <button class="btn" type="submit" ?disabled=${this._creatingKey}>${this._creatingKey ? 'Creating…' : 'Create Key'}</button>
              <button class="btn-ghost" type="button" @click=${() => this._loadKeys()}>Refresh</button>
            </div>
          </form>

          ${this._keysError ? html`<div class="msg-err">${this._keysError}</div>` : ''}
          ${this._keysLoading
            ? html`<div class="msg-info">Loading API keys…</div>`
            : this._keys.length === 0
              ? html`<div class="msg-info">No API keys created yet.</div>`
              : html`
                <div class="list">
                  ${this._keys.map(k => {
                    const status = apiKeyStatus(k)
                    const pillCls = status === 'active' ? 'ok' : status === 'revoked' ? 'bad' : 'warn'
                    return html`
                      <div class="row">
                        <div class="row-main">
                          <div class="kv">
                            <strong>${k.name}</strong>
                            <span class="sub">${k.key_prefix}…</span>
                            <span class="pill ${pillCls}">${status}</span>
                          </div>
                          <div>
                            ${(k.allowed_workspaces ?? []).length > 0
                              ? (k.allowed_workspaces ?? []).map(w => html`<span class="chip">ws:${w}</span>`)
                              : html`<span class="chip">ws:*</span>`}
                            ${(k.allowed_profiles ?? []).length > 0
                              ? (k.allowed_profiles ?? []).map(p => html`<span class="chip">mcp:${p}</span>`)
                              : html`<span class="chip">mcp:*</span>`}
                            <span class="sub">created ${formatDate(k.created_at)}</span>
                          </div>
                        </div>
                        <button
                          class="btn-danger"
                          type="button"
                          ?disabled=${status === 'revoked' || this._revokingKeyId === k.id}
                          @click=${() => this._revokeKey(k.id)}
                        >${this._revokingKeyId === k.id ? 'Revoking…' : 'Revoke'}</button>
                      </div>
                    `
                  })}
                </div>
              `}
        </div>
      </div>
    `
  }

  private _renderStackVerifyPanel(): TemplateResult {
    const res = this._stackResult
    return html`
      <div class="panel">
        <div class="panel-h">
          <h2>Author != Judge Stack Verify</h2>
          ${res ? html`<span class="pill ${res.ready_to_land ? 'ok' : 'bad'}">${res.ready_to_land ? 'READY TO LAND' : 'BLOCKED'}</span>` : ''}
        </div>
        <div class="body">
          <form class="form-row" @submit=${this._verifyStack}>
            <label class="field">Base ref
              <input .value=${this._stackBase} @input=${(e: Event) => { this._stackBase = (e.target as HTMLInputElement).value }} placeholder="HEAD~5" />
            </label>
            <label class="field">Head ref
              <input .value=${this._stackHead} @input=${(e: Event) => { this._stackHead = (e.target as HTMLInputElement).value }} placeholder="HEAD" />
            </label>
            <button class="btn" type="submit" ?disabled=${this._stackLoading}>${this._stackLoading ? 'Verifying…' : 'Verify Stack'}</button>
          </form>

          ${this._stackError ? html`<div class="msg-err">${this._stackError}</div>` : ''}
          ${!res && !this._stackLoading && !this._stackError
            ? html`<div class="msg-info">Enter a base and head Git ref to inspect contiguous patch-id verdicts.</div>`
            : ''}
          ${res ? html`
            <div class="kv">
              <span class="pill ${res.ready_to_land ? 'ok' : 'bad'}">${res.verified_contiguous} / ${res.total_commits} verified</span>
              <span class="sub">ceiling ${shortSha(res.ceiling_sha)}</span>
            </div>
            ${res.first_blocker_reason ? html`<div class="msg-warn">Blocker (${shortSha(res.first_blocker_sha)}): ${res.first_blocker_reason}</div>` : ''}
            <div class="list">
              ${(res.commits ?? []).map(c => html`
                <div class="row">
                  <div class="row-main">
                    <div class="kv">
                      <span class="mono">${shortSha(c.sha)}</span>
                      <span class="sub">pid:${shortSha(c.patch_id)}</span>
                      <span class="pill ${c.verified ? 'ok' : 'bad'}">${c.verdict || (c.verified ? 'PASS' : 'UNVERIFIED')}</span>
                    </div>
                    <div class="subj" title=${c.subject}>${c.subject}</div>
                    ${c.judge_id ? html`<span class="sub">judge: ${c.judge_id}</span>` : ''}
                    ${c.reason ? html`<span class="sub">${c.reason}</span>` : ''}
                  </div>
                </div>
              `)}
            </div>
          ` : ''}
        </div>
      </div>
    `
  }

  private _renderDecisionTrailPanel(): TemplateResult {
    const res = this._trailResult
    const preview = res ? previewTsvLines(res.tsv, 15) : null
    return html`
      <div class="panel">
        <div class="panel-h">
          <h2>Decision Trail TSV Export</h2>
          ${res ? html`<span class="count">${res.row_count} rows</span>` : ''}
        </div>
        <div class="body">
          <div class="form-row">
            <label class="field">Session ID (optional)
              <input .value=${this._trailSessionId} @input=${(e: Event) => { this._trailSessionId = (e.target as HTMLInputElement).value; this._trailResult = null; this._trailError = '' }} placeholder="latest or active session" />
            </label>
            <button class="btn" type="button" ?disabled=${this._trailLoading} @click=${() => this._loadTrail()}>${this._trailLoading ? 'Loading…' : 'Load Trail'}</button>
            <button class="btn-ghost" type="button" ?disabled=${this._trailLoading} @click=${() => this._downloadTrail()}>Download TSV</button>
          </div>

          ${this._trailError ? html`<div class="msg-err">${this._trailError}</div>` : ''}
          ${res && preview ? html`
            <div class="kv">
              <span class="sub">session: ${res.session_id}</span>
              <span class="sub">rows: ${res.row_count}</span>
              ${preview.truncated ? html`<span class="pill muted">showing first 15 lines</span>` : ''}
            </div>
            <pre class="box">${preview.lines.join('\n')}</pre>
          ` : !this._trailLoading && !this._trailError
            ? html`<div class="msg-info">Load a session trail to preview and export spreadsheet-safe TSV.</div>`
            : ''}
        </div>
      </div>
    `
  }

  private _renderAntiLoopPanel(): TemplateResult {
    const res = this._resumeResult
    return html`
      <div class="panel">
        <div class="panel-h">
          <h2>Anti-Loop & Compact Resume</h2>
          ${res ? html`<span class="pill ${res.token_estimate <= res.max_tokens ? 'ok' : 'bad'}">${res.token_estimate} / ${res.max_tokens} tok</span>` : ''}
        </div>
        <div class="body">
          <div class="form-row">
            <label class="field">Card ID
              <input .value=${this._resumeCardId} @input=${(e: Event) => { this._resumeCardId = (e.target as HTMLInputElement).value; this._attemptResult = null; this._attemptError = '' }} placeholder="CD-..." />
            </label>
            <label class="field">Session ID
              <input .value=${this._resumeSessionId} @input=${(e: Event) => { this._resumeSessionId = (e.target as HTMLInputElement).value; this._attemptResult = null; this._attemptError = '' }} placeholder="active session" />
            </label>
            <label class="field" style="flex:0 0 90px">Max tok
              <input type="number" min="1" max="400" .value=${this._resumeMaxTokens} @input=${(e: Event) => { this._resumeMaxTokens = (e.target as HTMLInputElement).value }} />
            </label>
            <button class="btn" type="button" ?disabled=${this._resumeLoading} @click=${() => this._loadResume()}>${this._resumeLoading ? 'Loading…' : 'Load Resume'}</button>
          </div>

          ${this._resumeError ? html`<div class="msg-err">${this._resumeError}</div>` : ''}
          ${this._resumeLoading && !res
            ? html`<div class="msg-info">Loading compact resume…</div>`
            : res ? html`
              <div class="kv">
                ${res.session_id ? html`<span class="sub">session: ${res.session_id}</span>` : ''}
                ${res.truncated ? html`<span class="pill warn">truncated</span>` : ''}
                <button class="btn-ghost" type="button" @click=${() => this._copyText(res.summary, 'resume')}>Copy Summary</button>
                ${this._copiedResume ? html`<span class="copy-note">Copied</span>` : ''}
              </div>
              ${res.purpose ? html`<div class="sub">GOAL: ${res.purpose}</div>` : ''}
              ${res.last_action || res.plan_state ? html`<div class="sub">NEXT: ${[res.last_action, res.plan_state].filter(Boolean).join(' · ')}</div>` : ''}
              ${(res.dead_ends ?? []).length > 0 ? html`
                <div class="list" style="gap:6px">
                  ${(res.dead_ends ?? []).map(d => html`
                    <div class="dead-end">
                      <span class="pill bad">x${d.count} ${d.fingerprint}</span>
                      <span> ${d.approach} → ${d.error_summary}</span>
                    </div>
                  `)}
                </div>
              ` : html`<div class="msg-info">No dead-end failed attempts recorded for this scope.</div>`}
              ${(res.decisions ?? []).length > 0 ? html`
                <div class="list">
                  ${(res.decisions ?? []).map(dec => html`<div class="row"><span class="sub">• ${dec}</span></div>`)}
                </div>
              ` : ''}
              <pre class="box">${res.summary}</pre>
            ` : ''}

          <details>
            <summary>Log Failed Attempt</summary>
            <form class="body" style="padding:10px 0 0" @submit=${this._submitAttempt}>
              <div class="form-grid">
                <label class="field">Card ID (optional)
                  <input .value=${this._attemptCardId} @input=${(e: Event) => { this._attemptCardId = (e.target as HTMLInputElement).value }} placeholder=${this._resumeCardId || 'CD-...'} />
                </label>
                <label class="field">Approach
                  <input .value=${this._attemptApproach} @input=${(e: Event) => { this._attemptApproach = (e.target as HTMLInputElement).value }} placeholder="Tried command or edit" />
                </label>
              </div>
              <label class="field">Error summary
                <textarea .value=${this._attemptErrorSummary} @input=${(e: Event) => { this._attemptErrorSummary = (e.target as HTMLTextAreaElement).value }} placeholder="Exact failure summary"></textarea>
              </label>
              <div class="form-row">
                <button class="btn" type="submit" ?disabled=${this._attemptSubmitting}>${this._attemptSubmitting ? 'Recording…' : 'Record Attempt'}</button>
              </div>
              ${this._attemptError ? html`<div class="msg-err">${this._attemptError}</div>` : ''}
              ${this._attemptResult
                ? this._attemptResult.loop_detected
                  ? html`<div class="msg-warn">${this._attemptResult.warning || `Loop detected (${this._attemptResult.repeat_count}x).`}</div>`
                  : html`<div class="msg-info">Recorded (repeat_count=${this._attemptResult.repeat_count}, fp=${this._attemptResult.attempt.error_fingerprint}).</div>`
                : ''}
            </form>
          </details>
        </div>
      </div>
    `
  }

  render(): TemplateResult {
    return html`
      <div class="grid">
        ${this._renderApiKeysPanel()}
        ${this._renderStackVerifyPanel()}
        ${this._renderDecisionTrailPanel()}
        ${this._renderAntiLoopPanel()}
        <kb-lander-panel .workspaceId=${this._workspaceId}></kb-lander-panel>
      </div>
    `
  }
}

declare global {
  interface HTMLElementTagNameMap {
    'view-governance': ViewGovernance
  }
}
