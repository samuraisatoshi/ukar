// workspace-ui.js — client-side behaviour for Ukar UI pages.

// ── Kanban board scroll indicator ────────────────────────────────────────────
function initBoardScroll() {
  var board = document.getElementById('kb-board');
  if (!board) return;
  var wrap = board.parentElement;
  function update() {
    var atEnd = board.scrollLeft + board.clientWidth >= board.scrollWidth - 4;
    wrap.classList.toggle('at-end', atEnd);
  }
  board.addEventListener('scroll', update, {passive: true});
  update();
}
document.addEventListener('DOMContentLoaded', initBoardScroll);
// re-init after htmx swaps (tab switches reload the board partial)
document.addEventListener('htmx:afterSwap', function(e) {
  if (e.detail && e.detail.target && e.detail.target.id === 'tab-content') {
    initBoardScroll();
  }
});



// ── Tree / Flat view toggle ───────────────────────────────────────────────────
function setView(v) {
  localStorage.setItem('ws-view', v);
  var tree = document.getElementById('view-tree');
  var flat = document.getElementById('view-flat');
  var btnTree = document.getElementById('btn-tree');
  var btnFlat = document.getElementById('btn-flat');
  if (!tree || !flat) return;
  tree.classList.toggle('hidden', v !== 'tree');
  flat.classList.toggle('hidden', v !== 'flat');
  ['bg-blue-600','text-white','border-blue-600'].forEach(function(cls) {
    btnTree && btnTree.classList.toggle(cls, v === 'tree');
    btnFlat && btnFlat.classList.toggle(cls, v !== 'tree');
  });
}

// Restore preference on load and wire toggle buttons via data-view delegation.
document.addEventListener('DOMContentLoaded', function() {
  setView(localStorage.getItem('ws-view') || 'tree');
  document.addEventListener('click', function(e) {
    var btn = e.target && e.target.closest('[data-view]');
    if (btn) setView(btn.getAttribute('data-view'));
  });
});

// ── Card modal (Kanban) ───────────────────────────────────────────────────────
function closeCardModal() {
  var c = document.getElementById('card-modal-container');
  if (c) c.innerHTML = '';
}

document.addEventListener('click', function(e) {
  // Overlay backdrop click
  if (e.target && e.target.classList.contains('ukar-modal-overlay')) {
    closeCardModal();
    return;
  }
  // × close button
  if (e.target && e.target.closest('[data-close-card-modal]')) {
    closeCardModal();
    return;
  }
  // Workspace edit modal backdrop / close button
  if (e.target && e.target.id === 'ws-modal') {
    e.target.remove();
    return;
  }
  if (e.target && e.target.closest('[data-close-modal]')) {
    var m = document.getElementById('ws-modal');
    if (m) m.remove();
  }
});

document.addEventListener('keydown', function(e) {
  if (e.key === 'Escape') {
    closeCardModal();
    var m = document.getElementById('ws-modal');
    if (m) m.remove();
  }
});

// ── Workspace detail tabs ─────────────────────────────────────────────────────
function wsTab(name) {
  ['overview','branches','terminal'].forEach(function(t) {
    var btn = document.getElementById('tab-btn-' + t);
    if (btn) btn.classList.toggle('active', t === name);
  });
  var tc = document.getElementById('ws-tab-content');
  var tp = document.getElementById('ws-terminal-panel');
  if (name === 'terminal') {
    if (tc) tc.style.display = 'none';
    if (tp) tp.style.display = 'block';
  } else {
    if (tc) tc.style.display = '';
    if (tp) tp.style.display = 'none';
  }
}
