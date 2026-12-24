import { LitElement, html, svg, css, type TemplateResult, type SVGTemplateResult } from 'lit'
import { customElement, property } from 'lit/decorators.js'
import { sharedStyles } from '../styles/shared'

const VIEW_W = 300
const VIEW_H = 66

/** Maps a value series to `{x,y}` points inside the 300x66 viewBox (0 floor, y inverted). */
function toCoords(values: number[], max: number): Array<[number, number]> {
  const n = values.length
  const span = max || 1
  return values.map((v, i) => {
    const x = n > 1 ? (i / (n - 1)) * VIEW_W : 0
    const y = VIEW_H - (v / span) * VIEW_H
    return [x, y]
  })
}

function linePath(coords: Array<[number, number]>): string {
  return coords.map(([x, y], i) => `${i === 0 ? 'M' : 'L'}${x},${y}`).join(' ')
}

function areaPath(coords: Array<[number, number]>): string {
  if (!coords.length) return ''
  const [x0] = coords[0]
  const [xn] = coords[coords.length - 1]
  return `${linePath(coords)} L${xn},${VIEW_H} L${x0},${VIEW_H} Z`
}

/**
 * Sprint burndown sparkline, faithful to the mockup `.spark`: an SVG area +
 * line (gradient fill, accent stroke, dot on the last point), an optional
 * dashed "ideal" overlay, and a `.legend` row. Reused by Mission Control and
 * Sprints. Empty state (no active sprint) renders `.kb-empty`.
 */
@customElement('kb-burndown-spark')
export class KbBurndownSpark extends LitElement {
  static styles = [
    sharedStyles,
    css`
      :host { display: block; }

      /* .spark/.legend/.kb-empty come from sharedStyles; only the
         right-hand legend accent color is specific to this component. */
      .legend .right { color: var(--accent); }
    `,
  ]

  @property({ type: Array }) points: number[] = []
  @property({ type: Array, attribute: 'ideal-points' }) idealPoints?: number[]
  @property({ type: String, attribute: 'legend-left' }) legendLeft = ''
  @property({ type: String, attribute: 'legend-right' }) legendRight = ''

  private _svg(): SVGTemplateResult {
    const max = Math.max(...this.points, ...(this.idealPoints ?? []), 1)
    const coords = toCoords(this.points, max)
    const last = coords[coords.length - 1]
    const idealCoords = this.idealPoints ? toCoords(this.idealPoints, max) : null

    return svg`
      <svg viewBox="0 0 ${VIEW_W} ${VIEW_H}" preserveAspectRatio="none">
        <defs>
          <linearGradient id="spark-grad" x1="0" y1="0" x2="0" y2="1">
            <stop offset="0%" stop-color="var(--accent)" stop-opacity="0.35"></stop>
            <stop offset="100%" stop-color="var(--accent)" stop-opacity="0"></stop>
          </linearGradient>
        </defs>
        <path d="${areaPath(coords)}" fill="url(#spark-grad)"></path>
        ${idealCoords
          ? svg`<path d="${linePath(idealCoords)}" stroke="var(--text-muted)" stroke-width="2" stroke-dasharray="3 3" fill="none"></path>`
          : ''}
        <path d="${linePath(coords)}" stroke="var(--accent)" stroke-width="2" fill="none"></path>
        ${last ? svg`<circle cx="${last[0]}" cy="${last[1]}" r="3" fill="var(--accent)"></circle>` : ''}
      </svg>
    `
  }

  render(): TemplateResult {
    if (!this.points.length) {
      return html`<div class="spark"><div class="kb-empty">No active sprint.</div></div>`
    }
    return html`
      <div class="spark">
        ${this._svg()}
        <div class="legend">
          <span>${this.legendLeft}</span>
          <span class="right">${this.legendRight}</span>
        </div>
      </div>
    `
  }
}

declare global {
  interface HTMLElementTagNameMap { 'kb-burndown-spark': KbBurndownSpark }
}
