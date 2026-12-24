#!/usr/bin/env node
/**
 * ukar-kanban entry point — kanban/workspace/context/roadmap profile over
 * ukar-core. Thin wrapper around the shared bootstrap; see src/profiles.ts.
 */

import { run } from "./bootstrap.js";

run("kanban");
