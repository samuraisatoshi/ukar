#!/usr/bin/env node
/**
 * ukar-mcp entry point — the "all" profile (every tool group), back-compatible
 * with the pre-split server. Set UKAR_MCP_PROFILE=code|infra|data to run a
 * focused profile from this same binary; otherwise use the dedicated bins
 * (ukar-code / ukar-infra / ukar-data). See src/profiles.ts.
 */

import { run } from "./bootstrap.js";
import { isProfile, type Profile } from "./profiles.js";

const raw = process.env["UKAR_MCP_PROFILE"];
const profile: Profile = raw !== undefined && isProfile(raw) ? raw : "all";

run(profile);
