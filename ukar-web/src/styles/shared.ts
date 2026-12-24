import { css } from 'lit'

/**
 * Obsidian Grid — shared design-system primitives, ported verbatim from the
 * approved Mission Control mockup. Included in each component's `static styles`
 * so the visual language (dots, panels, stat tiles, bars, pills) stays
 * identical across the shadow-DOM boundary. Component-specific layout lives in
 * the component itself; only cross-view primitives belong here.
 */
export const sharedStyles = css`
  /* Status dots */
  .dot {
    width: 7px;
    height: 7px;
    border-radius: 50%;
    flex: 0 0 auto;
  }
  .dot.on { background: var(--good); box-shadow: 0 0 8px var(--good); }
  .dot.live { background: var(--live); box-shadow: 0 0 8px var(--live); animation: dot-pulse 1.8s ease-in-out infinite; }
  .dot.idle { background: var(--text-muted); }
  .dot.warn { background: var(--warn); }
  .dot.crit { background: var(--crit); box-shadow: 0 0 8px var(--crit); }
  @keyframes dot-pulse {
    0%, 100% { opacity: 1; transform: scale(1); }
    50% { opacity: 0.45; transform: scale(0.82); }
  }
  @media (prefers-reduced-motion: reduce) {
    .dot.live { animation: none; }
  }

  /* Panels */
  .panel {
    background: var(--bg-surface);
    border: 1px solid var(--border);
    border-radius: var(--radius-lg);
    display: flex;
    flex-direction: column;
    overflow: hidden;
  }
  .panel-h {
    display: flex;
    align-items: center;
    gap: var(--sp-3);
    padding: var(--sp-4) var(--sp-5);
    border-bottom: 1px solid var(--border-dim);
  }
  .panel-h h2 {
    font-family: var(--font-display);
    font-size: 13.5px;
    font-weight: 600;
    letter-spacing: 0.02em;
    color: var(--text-primary);
  }
  .panel-h .count {
    font-family: var(--font-mono);
    font-size: 11px;
    color: var(--text-muted);
  }
  .panel-h .rt {
    margin-left: auto;
    display: flex;
    align-items: center;
    gap: var(--sp-2);
    font-family: var(--font-mono);
    font-size: 10.5px;
    color: var(--live);
  }

  /* Stat tiles */
  .stats {
    display: grid;
    grid-template-columns: repeat(5, 1fr);
    gap: var(--sp-4);
  }
  .stat {
    background: var(--bg-surface);
    border: 1px solid var(--border);
    border-radius: var(--radius-lg);
    padding: var(--sp-4) var(--sp-5);
  }
  .stat .k {
    font-family: var(--font-mono);
    font-size: 10px;
    letter-spacing: 0.13em;
    text-transform: uppercase;
    color: var(--text-muted);
    display: flex;
    align-items: center;
    gap: var(--sp-2);
  }
  .stat .v {
    font-family: var(--font-display);
    font-size: 30px;
    font-weight: 700;
    margin-top: var(--sp-2);
    line-height: 1;
    font-variant-numeric: tabular-nums;
    color: var(--text-primary);
  }
  .stat .v small { font-size: 15px; color: var(--text-muted); font-weight: 600; }
  .stat .m {
    font-family: var(--font-mono);
    font-size: 11px;
    color: var(--text-secondary);
    margin-top: var(--sp-2);
  }
  .stat .m .up { color: var(--good); }
  .stat .m .dn { color: var(--crit); }

  /* Progress bar */
  .bar {
    height: 4px;
    border-radius: 20px;
    background: var(--bg-raised);
    margin-top: var(--sp-3);
    overflow: hidden;
  }
  .bar > i {
    display: block;
    height: 100%;
    border-radius: 20px;
    background: linear-gradient(90deg, var(--accent-dim), var(--accent));
  }

  /* Layout grids */
  .grid2 {
    display: grid;
    grid-template-columns: minmax(0, 1fr) minmax(0, 1.15fr);
    gap: var(--sp-6);
  }
  .grid3 {
    display: grid;
    grid-template-columns: 1.3fr 1fr 1fr;
    gap: var(--sp-6);
  }
  .content {
    padding: var(--sp-6);
    display: flex;
    flex-direction: column;
    gap: var(--sp-6);
    max-width: 1440px;
    width: 100%;
  }

  /* Pills */
  .pill {
    font-family: var(--font-mono);
    font-size: 9.5px;
    letter-spacing: 0.07em;
    text-transform: uppercase;
    padding: 2px 8px;
    border-radius: 20px;
    white-space: nowrap;
  }
  .pill.done { color: var(--good); background: color-mix(in srgb, var(--good) 14%, transparent); }
  .pill.prog { color: var(--live); background: var(--live-glow); }
  .pill.back { color: var(--text-secondary); background: var(--bg-raised); }
  .pill.appr { color: var(--low); background: color-mix(in srgb, var(--low) 14%, transparent); }

  /* Generic rows / list items */
  .rows {
    display: flex;
    flex-direction: column;
  }
  .erow {
    display: grid;
    grid-template-columns: auto 1fr auto auto;
    align-items: center;
    gap: var(--sp-4);
    padding: var(--sp-4) var(--sp-5);
    border-bottom: 1px solid var(--border-dim);
  }
  .erow:last-child { border-bottom: 0; }
  .erow:hover { background: var(--bg-hover); }
  .erow .eid { font-family: var(--font-mono); font-size: 11px; color: var(--text-muted); }
  .erow .etitle { color: var(--text-primary); font-size: 13px; }
  .erow .eprog { width: 120px; }

  /* Event feed */
  .feed {
    display: flex;
    flex-direction: column;
    overflow: hidden;
  }
  .ev {
    display: grid;
    grid-template-columns: auto auto 1fr auto;
    align-items: baseline;
    gap: var(--sp-3);
    padding: var(--sp-3) var(--sp-5);
    border-bottom: 1px solid var(--border-dim);
    font-size: 12.5px;
  }
  .ev:last-child { border-bottom: 0; }
  .ev .t { font-family: var(--font-mono); font-size: 10.5px; color: var(--text-muted); font-variant-numeric: tabular-nums; }
  .ev .tag { font-family: var(--font-mono); font-size: 9.5px; letter-spacing: 0.07em; text-transform: uppercase; padding: 1px 6px; border-radius: 4px; }
  .tag.a2a { color: var(--accent); background: var(--accent-glow); }
  .tag.card { color: var(--low); background: color-mix(in srgb, var(--low) 14%, transparent); }
  .tag.deploy { color: var(--live); background: var(--live-glow); }
  .tag.gov { color: var(--good); background: color-mix(in srgb, var(--good) 14%, transparent); }
  .ev .who { color: var(--text-primary); font-family: var(--font-mono); font-size: 11.5px; }
  .ev .msg { color: var(--text-secondary); }
  .ev .msg b { color: var(--text-primary); font-weight: 500; }

  /* Gates */
  .gates {
    padding: var(--sp-4) var(--sp-5);
    display: flex;
    flex-direction: column;
    gap: var(--sp-3);
  }
  .gate {
    display: flex;
    align-items: center;
    gap: var(--sp-3);
    font-family: var(--font-mono);
    font-size: 12px;
  }
  .gate .g-name { color: var(--text-secondary); }
  .gate .g-st { margin-left: auto; font-size: 10px; letter-spacing: 0.06em; text-transform: uppercase; }
  .g-pass { color: var(--good); }
  .g-block { color: var(--crit); }
  .g-run { color: var(--live); }

  /* Sparkline */
  .spark {
    padding: var(--sp-5);
    display: flex;
    flex-direction: column;
    gap: var(--sp-3);
    flex: 1;
  }
  .spark svg { width: 100%; height: 66px; overflow: visible; }
  .legend {
    display: flex;
    justify-content: space-between;
    font-family: var(--font-mono);
    font-size: 10.5px;
    color: var(--text-muted);
  }

  /* Soon banner tag */
  .soon-tag {
    font-family: var(--font-mono);
    font-size: 9.5px;
    letter-spacing: 0.1em;
    text-transform: uppercase;
    color: var(--live);
    border: 1px solid color-mix(in srgb, var(--live) 40%, transparent);
    padding: 2px 8px;
    border-radius: 20px;
    margin-left: var(--sp-3);
  }

  /* Empty-state utility (ports .dp-empty) */
  .kb-empty {
    color: var(--text-muted);
    font-family: var(--font-mono);
    font-size: 11px;
    padding: var(--sp-3) 0;
  }

  @media (max-width: 960px) {
    .stats { grid-template-columns: repeat(2, 1fr); }
    .grid2, .grid3 { grid-template-columns: 1fr; }
  }
`
