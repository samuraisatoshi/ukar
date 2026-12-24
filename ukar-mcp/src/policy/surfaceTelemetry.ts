/**
 * Lightweight bounded in-memory telemetry for MCP tool calls (CD-ONTO-20).
 * Records call count, error count, and average/p95 latency with zero output overhead.
 */

const MAX_SAMPLES_PER_TOOL = 200;

interface ToolStats {
  calls: number;
  errors: number;
  latencies: number[];
  nextIdx: number;
}

export interface ToolTelemetryEntry {
  tool: string;
  calls: number;
  errors: number;
  avg_ms: number;
  p95_ms: number;
}

const statsByTool = new Map<string, ToolStats>();

/** Record one tool invocation in the bounded ring buffer. Never throws. */
export function recordToolCall(tool: string, durationMs: number, isError: boolean): void {
  try {
    let st = statsByTool.get(tool);
    if (!st) {
      st = { calls: 0, errors: 0, latencies: [], nextIdx: 0 };
      statsByTool.set(tool, st);
    }
    st.calls += 1;
    if (isError) st.errors += 1;
    const ms = Number.isFinite(durationMs) && durationMs >= 0 ? durationMs : 0;
    if (st.latencies.length < MAX_SAMPLES_PER_TOOL) {
      st.latencies.push(ms);
    } else {
      st.latencies[st.nextIdx] = ms;
      st.nextIdx = (st.nextIdx + 1) % MAX_SAMPLES_PER_TOOL;
    }
  } catch {
    // Telemetry must never break tool calls.
  }
}

/** Return sorted per-tool telemetry snapshot. */
export function getSurfaceTelemetrySnapshot(): ToolTelemetryEntry[] {
  const out: ToolTelemetryEntry[] = [];
  for (const [tool, st] of statsByTool.entries()) {
    const sorted = [...st.latencies].sort((a, b) => a - b);
    const sum = sorted.reduce((acc, v) => acc + v, 0);
    const avg = sorted.length > 0 ? sum / sorted.length : 0;
    const p95Idx = sorted.length > 0 ? Math.min(sorted.length - 1, Math.floor(sorted.length * 0.95)) : 0;
    const p95 = sorted.length > 0 ? sorted[p95Idx] : 0;
    out.push({
      tool,
      calls: st.calls,
      errors: st.errors,
      avg_ms: Math.round(avg * 100) / 100,
      p95_ms: Math.round(p95 * 100) / 100,
    });
  }
  return out.sort((a, b) => b.calls - a.calls || a.tool.localeCompare(b.tool));
}

/** Reset all in-memory telemetry samples. */
export function resetSurfaceTelemetry(): void {
  statsByTool.clear();
}
