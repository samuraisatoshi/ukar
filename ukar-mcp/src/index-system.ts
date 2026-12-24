#!/usr/bin/env node
/**
 * ukar-system entry point — execution/ops profile over ukar-core (PTY, shell,
 * bash analysis, healthcheck, bootstrap). Thin wrapper around the shared
 * bootstrap; see src/profiles.ts. Created in EP-070 W3.
 */

import { run } from "./bootstrap.js";

run("system");

