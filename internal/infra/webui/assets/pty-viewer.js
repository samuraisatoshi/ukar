/* pty-viewer.js — xterm.js initialisation + SSE stream bridge (CD-325, CD-WEB-001) */
(function () {
  var container = document.getElementById('xterm-container');
  if (!container) { return; }

  var sessionId = container.dataset.sessionId;
  if (!sessionId) { return; }

  var term = new Terminal({
    disableStdin: true,
    convertEol: true,
    scrollback: 5000,
    theme: {
      background: '#0d1117',
      foreground: '#c9d1d9',
      cursor: '#58a6ff',
    },
  });

  var fitAddon = new FitAddon();
  term.loadAddon(fitAddon);
  term.open(container);

  /* First fit after layout paint — rAF ensures the DOM has rendered. */
  requestAnimationFrame(function () {
    fitAddon.fit();
  });

  window.addEventListener('resize', function () {
    fitAddon.fit();
  });

  var es = new EventSource('/ui/pty/' + sessionId + '/stream');

  es.onmessage = function (e) {
    /* Data is base64-encoded raw PTY bytes; decode before writing. */
    var binary = atob(e.data);
    var bytes = new Uint8Array(binary.length);
    for (var i = 0; i < binary.length; i++) {
      bytes[i] = binary.charCodeAt(i);
    }
    term.write(bytes);
  };

  es.addEventListener('close', function () {
    term.write('\r\n\x1b[33m[session ended]\x1b[0m\r\n');
    es.close();
  });

  es.onerror = function () {
    term.write('\r\n\x1b[31m[stream disconnected]\x1b[0m\r\n');
    es.close();
  };
})();
