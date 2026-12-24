import { LitElement, html, css, type TemplateResult } from 'lit'
import { customElement, state, query } from 'lit/decorators.js'
import { sharedStyles } from '../styles/shared'
import { UNAUTHORIZED_EVENT } from '../api/csrf'

const BASE_URL = import.meta.env.VITE_UKAR_BASE_URL ?? ''

/**
 * Console login (CD-SEC-CONSOLE-LOGIN-SESSION). It opens when the API answers 401. The operator gives the API
 * token once; POST /auth/login sets an HttpOnly session cookie. The token stays only in the input, and is never stored.
 */
@customElement('kb-login-dialog')
export class KbLoginDialog extends LitElement {
  static styles = [
    sharedStyles,
    css`
      :host { display: contents; }
      .backdrop {
        position: fixed; inset: 0; z-index: 1000;
        display: flex; align-items: center; justify-content: center;
        background: rgba(0, 0, 0, 0.55);
      }
      form {
        display: flex; flex-direction: column; gap: 12px;
        min-width: 320px; padding: 24px; border-radius: 8px;
        background: var(--bg-panel, #1b1d22); color: var(--fg, #e6e6e6);
      }
      input { padding: 8px; font: inherit; }
      .error { color: var(--danger, #f87171); font-size: 0.9em; }
    `,
  ]

  @state() private open = false
  @state() private busy = false
  @state() private error = ''
  @query('input') private input?: HTMLInputElement

  private readonly onUnauthorized = (): void => {
    this.open = true
  }

  connectedCallback(): void {
    super.connectedCallback()
    window.addEventListener(UNAUTHORIZED_EVENT, this.onUnauthorized)
  }

  disconnectedCallback(): void {
    window.removeEventListener(UNAUTHORIZED_EVENT, this.onUnauthorized)
    super.disconnectedCallback()
  }

  private async submit(e: Event): Promise<void> {
    e.preventDefault()
    const token = this.input?.value ?? ''
    if (!token) return
    this.busy = true
    this.error = ''
    try {
      const res = await fetch(`${BASE_URL}/auth/login`, {
        method: 'POST',
        credentials: 'same-origin',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ token }),
      })
      if (res.status !== 204) {
        this.error = res.status === 401 ? 'Wrong API token.' : `Login failed: HTTP ${res.status}.`
        return
      }
      window.location.reload()
    } catch (err) {
      this.error = `Login failed: ${err instanceof Error ? err.message : String(err)}.`
    } finally {
      if (this.input) this.input.value = ''
      this.busy = false
    }
  }

  render(): TemplateResult {
    if (!this.open) return html``
    return html`
      <div class="backdrop" role="dialog" aria-modal="true" aria-labelledby="login-title">
        <form @submit=${this.submit}>
          <strong id="login-title">Log in to Ukar</strong>
          <label>API token
            <input type="password" autocomplete="off" required ?disabled=${this.busy} />
          </label>
          ${this.error ? html`<span class="error">${this.error}</span>` : ''}
          <button type="submit" ?disabled=${this.busy}>Log in</button>
        </form>
      </div>
    `
  }
}
