/**
 * Shared coordinates for the Playwright e2e harness.
 *
 * Imported by both playwright.config.ts (to wire the webServers) and the spec
 * files (to drive the stub control-plane). Kept dependency-free so it loads in
 * Playwright's TS runner without a build step.
 */

/** Port the stub ukar-core listens on. */
export const STUB_PORT = 8099;
/** Base URL the Next BFF is pointed at via UKAR_CORE_URL. */
export const STUB_URL = `http://127.0.0.1:${STUB_PORT}`;

/** Port the Next viewer is served on during e2e. */
export const VIEWER_PORT = 3100;
/** Base URL Playwright navigates against. */
export const VIEWER_URL = `http://127.0.0.1:${VIEWER_PORT}`;

/**
 * A secret-looking sentinel embedded in the stub payloads as an UN-mapped
 * passthrough field. The BFF DTO mappers (toBoardDTO/toPipelineDTO) copy only
 * allowlisted fields, so this string must NEVER reach the browser DOM. The
 * leak spec asserts its absence.
 */
export const SECRET_SENTINEL = "ukar-sk-DEADBEEF-LEAK-SENTINEL";
