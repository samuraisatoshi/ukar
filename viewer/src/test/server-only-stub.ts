/**
 * Test stub for the `server-only` package.
 *
 * `server-only` throws at import time outside a React Server Components
 * bundle. Under vitest (plain Node) we alias it to this no-op so server
 * modules — which legitimately import "server-only" in production — remain
 * unit-testable. Production builds still resolve the real package, so the
 * server-only guarantee is unchanged.
 */
export {};
