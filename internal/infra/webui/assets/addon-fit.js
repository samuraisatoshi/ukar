/* addon-fit.js — FitAddon local para xterm.js 5.x (CD-WEB-001)
 * Sem acesso a APIs privadas (_core, _renderService).
 * API pública compatível com @xterm/addon-fit:
 *   const fit = new FitAddon();
 *   terminal.loadAddon(fit);
 *   fit.fit();
 */
(function (global) {
  'use strict';

  function FitAddon() {
    this._terminal = null;
  }

  FitAddon.prototype.activate = function (terminal) {
    this._terminal = terminal;
  };

  FitAddon.prototype.dispose = function () {
    this._terminal = null;
  };

  /* Measure character cell size from rendered DOM or font fallback. */
  FitAddon.prototype._measureCell = function () {
    var term = this._terminal;
    if (!term || !term.element) { return null; }

    /* Primary: measure from the actual rendered rows + viewport. */
    var rowEl   = term.element.querySelector('.xterm-rows > div');
    var viewport = term.element.querySelector('.xterm-viewport');
    if (rowEl && viewport && rowEl.offsetHeight > 0 && term.cols > 0) {
      return {
        width:  viewport.clientWidth / term.cols,
        height: rowEl.offsetHeight,
      };
    }

    /* Fallback: font-based measurement via a hidden test span. */
    var opts = term.options;
    var span = document.createElement('span');
    span.style.cssText = [
      'visibility:hidden',
      'position:fixed',
      'top:-9999px',
      'white-space:pre',
      'font-family:' + (opts.fontFamily || 'monospace'),
      'font-size:'   + (opts.fontSize   || 15) + 'px',
    ].join(';');
    span.textContent = 'X';
    document.body.appendChild(span);
    var w = span.offsetWidth;
    var h = span.offsetHeight;
    document.body.removeChild(span);
    if (!w || !h) { return null; }
    return { width: w, height: h };
  };

  FitAddon.prototype.proposeDimensions = function () {
    var term = this._terminal;
    if (!term || !term.element) { return undefined; }
    var parent = term.element.parentElement;
    if (!parent) { return undefined; }

    var cell = this._measureCell();
    if (!cell) { return undefined; }

    var w = parent.clientWidth;
    var h = parent.clientHeight;
    if (!w || !h) { return undefined; }

    return {
      cols: Math.max(2, Math.floor(w / cell.width)),
      rows: Math.max(1, Math.floor(h / cell.height)),
    };
  };

  FitAddon.prototype.fit = function () {
    var dims = this.proposeDimensions();
    if (!dims) { return; }
    var term = this._terminal;
    if (!term) { return; }
    if (term.cols !== dims.cols || term.rows !== dims.rows) {
      term.resize(dims.cols, dims.rows);
    }
  };

  /* UMD export */
  if (typeof module !== 'undefined' && module.exports) {
    module.exports = { FitAddon: FitAddon };
  } else if (typeof define === 'function' && define.amd) {
    define(function () { return { FitAddon: FitAddon }; });
  } else {
    global.FitAddon = FitAddon;
  }

}(typeof globalThis !== 'undefined' ? globalThis : typeof window !== 'undefined' ? window : this));

