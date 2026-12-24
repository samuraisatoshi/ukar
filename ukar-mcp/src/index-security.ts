#!/usr/bin/env node
/**
 * ukar-security entry point — security profile (rbac tools) over ukar-core.
 * Thin wrapper around the shared bootstrap; see src/profiles.ts.
 */

import { run } from "./bootstrap.js";

run("security");
