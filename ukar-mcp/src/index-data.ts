#!/usr/bin/env node
/**
 * ukar-data entry point — data/semantic profile (rag tools) over ukar-core.
 * Thin wrapper around the shared bootstrap; see src/profiles.ts.
 */

import { run } from "./bootstrap.js";

run("data");
