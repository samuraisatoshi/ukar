// Tool output profile (CD-UKAR-RECEIPT-REFERENCE-CONTRACT): read once per MCP process.
// auto = legacy until the core answers with X-Ukar-Wire: v1, then lean; lean/legacy force it.

/** Effective profile of one call: lean shapes, today's shapes, or pure passthrough. */
export type ToolProfile = "lean" | "legacy" | "off";
/** Process setting: an explicit profile, or auto (capability detection). */
export type ProfileSetting = ToolProfile | "auto";

let cached: ProfileSetting | undefined;

/** Parses the two switches; an unknown UKAR_TOOL_PROFILE value is an error with context. */
export function parseProfile(env: NodeJS.ProcessEnv): ProfileSetting {
  if ((env.UKAR_TOOL_POLICY ?? "").trim().toLowerCase() === "off") return "off";
  const raw = (env.UKAR_TOOL_PROFILE ?? "").trim().toLowerCase();
  if (raw === "" || raw === "auto") return "auto";
  if (raw === "lean" || raw === "legacy") return raw;
  throw new Error(`UKAR_TOOL_PROFILE="${raw}" is not valid: use lean, legacy or auto (or UKAR_TOOL_POLICY=off)`);
}

/** Setting of this process; an invalid value falls to legacy with one stderr line. */
export function currentProfile(): ProfileSetting {
  if (cached !== undefined) return cached;
  try {
    cached = parseProfile(process.env);
  } catch (err: unknown) {
    process.stderr.write(`[ukar-mcp policy] ${(err as Error).message}; using legacy\n`);
    cached = "legacy";
  }
  return cached;
}

/** Test hook: forget the cached setting so the next read sees the current env. */
export function resetProfileCache(): void {
  cached = undefined;
}
