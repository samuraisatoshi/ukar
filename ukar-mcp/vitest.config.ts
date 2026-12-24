import { tmpdir } from "node:os";
import { join } from "node:path";
import { defineConfig } from "vitest/config";

// The output policy never writes to the real ~/.ukar from a test run.
const policyHome = join(tmpdir(), `ukar-mcp-vitest-${process.pid}`);

export default defineConfig({
  test: {
    environment: "node",
    globals: false,
    env: { UKAR_POLICY_HOME: policyHome, UKAR_EPOCH_DIR: join(policyHome, "session-epoch") },
  },
});
