#!/usr/bin/env node
/**
 * ukar-code entry point — code-intelligence profile (domain-map tools) over
 * ukar-core. Thin wrapper around the shared bootstrap; see src/profiles.ts.
 */

import { run } from "./bootstrap.js";

run("code");
