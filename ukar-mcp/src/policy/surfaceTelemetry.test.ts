import { beforeEach, describe, expect, it } from "vitest";
import {
  getSurfaceTelemetrySnapshot,
  recordToolCall,
  resetSurfaceTelemetry,
} from "./surfaceTelemetry.js";

describe("surfaceTelemetry", () => {
  beforeEach(() => resetSurfaceTelemetry());

  it("tracks calls, errors, avg, and p95 latency", () => {
    for (let i = 1; i <= 20; i++) {
      recordToolCall("context_pack", i * 10, i === 20);
    }
    recordToolCall("kanban_manage", 5, false);

    const snap = getSurfaceTelemetrySnapshot();
    expect(snap).toHaveLength(2);
    expect(snap[0].tool).toBe("context_pack");
    expect(snap[0].calls).toBe(20);
    expect(snap[0].errors).toBe(1);
    expect(snap[0].avg_ms).toBe(105);
    expect(snap[0].p95_ms).toBe(200);
    expect(snap[1].tool).toBe("kanban_manage");
  });

  it("bounds memory per tool via ring buffer", () => {
    for (let i = 0; i < 350; i++) {
      recordToolCall("file_read", 12, false);
    }
    const snap = getSurfaceTelemetrySnapshot();
    expect(snap[0].calls).toBe(350);
    expect(snap[0].avg_ms).toBe(12);
    expect(snap[0].p95_ms).toBe(12);
  });
});
