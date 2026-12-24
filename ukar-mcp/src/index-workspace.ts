#!/usr/bin/env node
/**
 * ukar-workspace entry point — workspace lifecycle/memory/session/metrics
 * profile over ukar-core. Thin wrapper around the shared bootstrap; see
 * src/profiles.ts. Created in EP-070 W1 to relieve the ukar-kanban overload.
 */

import { run } from "./bootstrap.js";

run("workspace");

