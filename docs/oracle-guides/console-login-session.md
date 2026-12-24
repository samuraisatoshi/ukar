title: "console login session — log in to the web console off loopback with a session cookie and CSRF header"
namespace: oracle
domain: governance
tags: [security, auth, session, csrf, cookie, web-console, requiretoken, cwe-352]
related_tools: [security.surface-check]
search_phrases:
  - "web console off loopback 401 login API token"
  - "RequireToken session cookie CSRF X-Ukar-CSRF"
  - "POST /auth/login __Host-ukar_session"
  - "console login does not work behind a reverse proxy"
  - "loopback bypass X-Forwarded-For UKAR_LOOPBACK_BYPASS off nginx haproxy"

## console-login-session
Card CD-SEC-CONSOLE-LOGIN-SESSION. Off loopback, every API route needs the API token, and no page holds it.
The console gets a 401, and shows a login dialog. The operator gives the API token once.
POST /auth/login compares it in constant time and starts a session of 12 hours.
The server sets 2 cookies. `__Host-ukar_session` holds the session id: HttpOnly, Secure, SameSite=Strict, Path=/.
`__Host-ukar_csrf` holds the CSRF value. It is readable, so the SPA can send it back.
RequireToken lets in a valid Bearer token, or a valid session cookie.
With the cookie, a POST, PUT, PATCH or DELETE also needs the header `X-Ukar-CSRF` with the CSRF value.
A request with an Authorization header is judged by that header alone. It never falls back to the cookie.
POST /auth/logout needs the session and the CSRF header. It deletes the session and clears both cookies.
Only POST /auth/login is a new open path. Logout stays behind RequireToken.

## console-login-session-parameters
- Login body: JSON `{"token": "<API token>"}`, at most 4 KiB.
- Session TTL: 12 hours, absolute. A request at or after the expiry gets 401.
- Store: in memory, at most 1000 live sessions. A restart of ukar-core logs everyone out.
- Code: `internal/infra/httpapi/auth_session.go` and `RequireToken(token, WithSessions(store))` in `internal/app/server.go`.
- SPA: `ukar-web/src/api/csrf.ts` and `ukar-web/src/components/kb-login-dialog.ts`.

## console-login-session-example
The status codes below show each case off loopback.
```text
POST /auth/login  {"token":"<right>"}            -> 204 and Set-Cookie for both cookies
POST /auth/login  {"token":"<wrong>"}            -> 401, no cookie
GET  /ui/api/...  cookie                         -> 200
POST /tools/x     cookie, no X-Ukar-CSRF          -> 403
POST /tools/x     cookie, right X-Ukar-CSRF       -> 200
POST /tools/x     Authorization: Bearer <right>  -> 200, no CSRF needed
GET  /tools/x     Authorization: Bearer <wrong> and a good cookie -> 401
```

## console-login-session-errors

- 403 "console login is off": ukar-core has no API token. Two empty values would compare equal, so login refuses.
- 403 "missing or wrong X-Ukar-CSRF header": the cookie is valid, but the unsafe request has no right CSRF value.
- 403 "proxied request refused: ukar-core has no API token": a request with a forwarding header, and no UKAR_API_TOKEN. Set the token.
- 401 from 127.0.0.1 behind a proxy: the request has a forwarding header, so it needs the token or a session. This is correct.
- Boot stops with "UKAR_LOOPBACK_BYPASS ...": the value is not on or off, or it is off with no UKAR_API_TOKEN.
- 503 "cannot start a console session": the store holds 1000 live sessions. Wait for an expiry or restart.
- The browser drops the cookies on plain HTTP. Secure cookies need HTTPS: use mTLS or a TLS proxy.

## console-login-session-antipatterns

- Do not put a proxy in front of ukar-core unless it adds a forwarding header, or UKAR_LOOPBACK_BYPASS=off is set. See the proxy section.
- Do not store the API token in localStorage, sessionStorage or a page. The session cookie replaces it.
- Do not add a broad Access-Control-Allow-Origin with credentials. The CSRF header defense then fails.
- Do not expect the old /ui/ server pages or the live domain map panel to write off loopback. They send no CSRF header.
- The embedded SPA gets the login dialog only after a release build of the bundle.

## console-login-session-proxy
Card CD-SEC-LOOPBACK-PROXY-BYPASS. A TLS proxy on the same host connects from 127.0.0.1.
RequireToken does not trust such a request when it has a forwarding header: Forwarded, X-Forwarded-For, X-Forwarded-Host, X-Forwarded-Proto, X-Real-Ip, Cf-Connecting-Ip or True-Client-Ip.
The request then needs a Bearer token or a console session. The value of the header is not read.
With an empty UKAR_API_TOKEN, a forwarded request gets 403. Set UKAR_API_TOKEN before you add a proxy.
Some proxies add no header by default. Add one:
```text
nginx:   proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
HAProxy: option forwardfor
Caddy, Traefik, Cloudflare Tunnel: they add X-Forwarded-For or Cf-Connecting-Ip by default.
```
An L4 proxy (stunnel, nginx stream, ssh -L) cannot add a header. Then set UKAR_LOOPBACK_BYPASS=off.
With it, every request needs the token or a session, also from loopback. Local MCP clients send `Authorization: Bearer $UKAR_API_TOKEN`.
Boot refuses UKAR_LOOPBACK_BYPASS=off with an empty token, and refuses any value but on or off.
On a loopback bind the console guard checks Host and Origin. If the proxy keeps the public Host, add that host to UKAR_CONSOLE_ALLOWED_HOSTS (comma list).
