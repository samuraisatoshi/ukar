import { css } from 'lit'

/** Styles for kb-explorer, split out to keep the component under the 550-LOC limit. */
export const explorerStyles = css`
  :host { display: flex; flex-direction: column; gap: var(--sp-5); height: 100%; }

  .hint { color: var(--text-muted); font-size: 12.5px; font-family: var(--font-mono); }

  .mode-groups { display: flex; align-items: center; gap: var(--sp-5); flex-wrap: wrap; }
  .mode-group-label {
    font-family: var(--font-mono); font-size: 10px; letter-spacing: 0.1em;
    text-transform: uppercase; color: var(--text-muted);
  }
  .mode-group { display: flex; gap: var(--sp-2); }
  .mode-btn {
    display: flex; align-items: center; gap: var(--sp-2); padding: var(--sp-2) var(--sp-4);
    border-radius: var(--radius-md); border: 1px solid var(--border); background: var(--bg-surface);
    color: var(--text-secondary); cursor: pointer; font-family: inherit; font-size: 13px;
    transition: var(--transition);
  }
  .mode-btn:hover { color: var(--text-primary); }
  .mode-btn.on { border-color: var(--accent); background: var(--accent-glow); color: var(--accent); }

  .crumbs {
    display: flex; align-items: center; gap: var(--sp-2); flex-wrap: wrap;
    font-size: 13px; padding-bottom: var(--sp-2); border-bottom: 1px solid var(--border);
  }
  .crumb-btn {
    border: 0; background: none; padding: 2px; cursor: pointer;
    font-family: inherit; font-size: 13px; color: var(--text-secondary);
  }
  .crumb-btn:hover { color: var(--text-primary); }
  .crumb-btn.active { color: var(--accent); }
  .crumb-sep { color: var(--border); }

  .columns {
    display: flex; gap: var(--sp-5); overflow-x: auto; max-height: 460px;
    padding-bottom: var(--sp-3); border-bottom: 1px solid var(--border);
  }
  .col { flex: 0 0 auto; display: flex; flex-direction: column; gap: var(--sp-2); overflow-y: auto; }
  .col-label {
    font-family: var(--font-mono); font-size: 10.5px; letter-spacing: 0.1em;
    text-transform: uppercase; color: var(--text-muted); padding-bottom: var(--sp-1);
  }
  .row {
    display: flex; align-items: center; justify-content: space-between; gap: var(--sp-2);
    padding: var(--sp-2) var(--sp-3); border-radius: var(--radius-md);
    border: 1px solid var(--border); background: var(--bg-surface); cursor: pointer;
    transition: border-color var(--transition), background var(--transition);
  }
  .row:hover { border-color: var(--text-muted); }
  .row.selected { border-color: var(--accent); background: var(--accent-glow); }
  .row.unlinked .row-title { color: var(--text-muted); font-style: italic; }
  .row-main { display: flex; align-items: center; gap: var(--sp-2); min-width: 0; }
  .row-title { font-size: 13px; color: var(--text-primary); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .row-chevron { color: var(--text-muted); font-size: 13px; flex: 0 0 auto; }
  .col-empty { color: var(--text-muted); font-family: var(--font-mono); font-size: 11.5px; padding: var(--sp-2) 0; }

  .detail {
    flex: 1; background: var(--bg-surface); border: 1px solid var(--border);
    border-radius: var(--radius-lg); padding: var(--sp-6); display: flex;
    flex-direction: column; gap: var(--sp-5); overflow-y: auto;
  }
  .detail-head { display: flex; align-items: flex-start; justify-content: space-between; gap: var(--sp-5); flex-wrap: wrap; }
  .detail-eyebrow { font-family: var(--font-mono); font-size: 10.5px; color: var(--text-muted); letter-spacing: 0.08em; text-transform: uppercase; }
  .detail-title { font-family: var(--font-display); font-size: 20px; font-weight: 700; margin-top: var(--sp-2); }
  .detail-badges { display: flex; gap: var(--sp-2); }
  .badge {
    font-family: var(--font-mono); font-size: 11px; padding: 4px 12px;
    border-radius: 20px; font-weight: 600;
  }

  .unlinked-warning {
    display: flex; align-items: center; gap: var(--sp-3); padding: var(--sp-3) var(--sp-4);
    border: 1px solid color-mix(in srgb, var(--warn) 40%, transparent);
    background: color-mix(in srgb, var(--warn) 10%, transparent);
    border-radius: var(--radius-md); font-size: 12.5px; color: var(--warn);
  }

  .tabs { display: flex; gap: var(--sp-1); border-bottom: 1px solid var(--border); }
  .tab {
    border: 0; background: none; font-family: inherit; font-size: 13px;
    padding: var(--sp-3) var(--sp-4); cursor: pointer; color: var(--text-muted);
    border-bottom: 2px solid transparent; margin-bottom: -1px;
  }
  .tab:hover { color: var(--text-primary); }
  .tab.active { color: var(--accent); border-bottom-color: var(--accent); }

  .tab-panel { display: flex; flex-direction: column; gap: var(--sp-4); }

  .empty-detail {
    flex: 1; display: flex; align-items: center; justify-content: center;
    text-align: center; color: var(--text-muted); font-size: 13.5px;
  }

  .dep-graph { position: relative; width: 100%; max-width: 560px; height: 160px; margin: var(--sp-2) auto 0; }
  .dep-box {
    position: absolute; top: 20px; width: 170px; height: 88px; box-sizing: border-box;
    padding: var(--sp-3); display: flex; align-items: center; justify-content: center;
    text-align: center; border-radius: var(--radius-lg); font-size: 12.5px;
  }
  .dep-box.side { background: var(--bg-raised); border: 1px solid var(--border); color: var(--text-secondary); }
  .dep-box.center { background: var(--accent-glow); border: 1px solid var(--accent); color: var(--text-primary); font-weight: 600; }
  .dep-note { position: absolute; top: 128px; width: 100%; text-align: center; font-size: 12px; color: var(--text-muted); }
`
