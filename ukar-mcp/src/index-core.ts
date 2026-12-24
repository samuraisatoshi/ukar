#!/usr/bin/env node
/**
 * ukar-core-lean entry point — 25-tool intent-oriented core profile over
 * ukar-core. Thin wrapper around the shared bootstrap; see src/profiles.ts.
 */

import { run } from "./bootstrap.js";

run("core");
