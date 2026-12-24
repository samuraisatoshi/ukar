/**
 * pty.spec.ts — E2E smoke tests para Ukar PTY web UI (CD-WEB-003)
 *
 * Cobre todos os 7 ACs do card:
 *   AC1: GET /ui/pty → 200 + launch form
 *   AC2: POST /ui/api/pty/sessions → HX-Redirect para /ui/pty/{uuid}
 *   AC3: página de sessão tem #xterm-container com data-session-id
 *   AC4: #xterm-container tem offsetHeight e offsetWidth > 0
 *   AC5: SSE /ui/pty/{id}/stream → Content-Type: text/event-stream
 *   AC6: DELETE sessão retorna 200 (sem 5xx)
 *   AC7: nenhuma referência a cdn.tailwindcss.com no HTML
 */
import { test, expect } from '@playwright/test';
import type { APIRequestContext } from '@playwright/test';

const UUID_RE = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/;

/** Cria uma sessão PTY via API e retorna o session ID. */
async function createSession(request: APIRequestContext): Promise<string> {
  const res = await request.post('/ui/api/pty/sessions', {
    form: { command: 'sh' },
  });
  expect(res.ok(), `createSession: POST falhou com ${res.status()}`).toBeTruthy();
  const redirect = res.headers()['hx-redirect'] ?? '';
  expect(redirect, 'HX-Redirect ausente').toMatch(/^\/ui\/pty\//);
  const sid = redirect.split('/').pop() ?? '';
  expect(sid, 'session ID inválido').toMatch(UUID_RE);
  return sid;
}

// AC1 — página de launch renderiza com status 200
test('GET /ui/pty retorna 200 com formulário de launch', async ({ request }) => {
  const res = await request.get('/ui/pty');
  expect(res.status()).toBe(200);
  const body = await res.text();
  expect(body).toContain('<form');
  expect(body).toContain('name="command"');
});

// AC7 — guarda de regressão: sem CDN Tailwind
test('pty page não contém referência CDN Tailwind', async ({ request }) => {
  const res = await request.get('/ui/pty');
  const body = await res.text();
  expect(body).not.toContain('cdn.tailwindcss.com');
});

// AC2 — POST cria sessão e retorna HX-Redirect para /ui/pty/{uuid}
test('POST /ui/api/pty/sessions cria sessão com redirect válido', async ({ request }) => {
  const sid = await createSession(request);
  expect(sid).toMatch(UUID_RE);
});

// AC3 — página da sessão tem #xterm-container com data-session-id correto
test('página de sessão renderiza xterm-container com data-session-id', async ({ request }) => {
  const sid = await createSession(request);
  const res = await request.get(`/ui/pty/${sid}`);
  expect(res.status()).toBe(200);
  const body = await res.text();
  expect(body).toContain('id="xterm-container"');
  expect(body).toContain(`data-session-id="${sid}"`);
});

// AC4 — xterm-container tem dimensões positivas após renderização
test('xterm-container tem offsetHeight e offsetWidth > 0 após render', async ({ page, request }) => {
  const sid = await createSession(request);
  await page.goto(`/ui/pty/${sid}`);
  await page.waitForLoadState('load');
  // rAF do FitAddon já disparou após 'load'
  const dims = await page.evaluate(() => {
    const el = document.getElementById('xterm-container');
    if (!el) return { w: 0, h: 0 };
    return { w: el.offsetWidth, h: el.offsetHeight };
  });
  expect(dims.w, 'offsetWidth deve ser > 0').toBeGreaterThan(0);
  expect(dims.h, 'offsetHeight deve ser > 0').toBeGreaterThan(0);
});

// AC5 — SSE endpoint retorna Content-Type: text/event-stream
test('SSE /ui/pty/{id}/stream retorna Content-Type text/event-stream', async ({ page, request }) => {
  const sid = await createSession(request);
  await page.goto('/ui/pty');
  const contentType = await page.evaluate(async (url) => {
    const ac = new AbortController();
    try {
      const res = await fetch(url, { signal: ac.signal });
      const ct = res.headers.get('content-type') ?? '';
      ac.abort();
      return ct;
    } catch {
      return '';
    }
  }, `/ui/pty/${sid}/stream`);
  expect(contentType).toContain('text/event-stream');
});

// AC6 — fechar sessão retorna 200 (sem 5xx)
test('DELETE /ui/api/pty/sessions/{id} fecha sessão sem erro', async ({ request }) => {
  const sid = await createSession(request);
  const res = await request.delete(`/ui/api/pty/sessions/${sid}`);
  expect(res.status()).toBe(200);
  const redirect = res.headers()['hx-redirect'] ?? '';
  expect(redirect).toBe('/ui/pty');
});

