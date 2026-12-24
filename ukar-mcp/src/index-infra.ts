#!/usr/bin/env node
/**
 * ukar-infra entry point — infrastructure profile (iac + deploy tools) over
 * ukar-core. Thin wrapper around the shared bootstrap; see src/profiles.ts.
 */

import { run } from "./bootstrap.js";

run("infra");
