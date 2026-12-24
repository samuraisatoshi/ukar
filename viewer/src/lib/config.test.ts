import { describe, expect, it } from "vitest";
import { BOARD_POLL_MS, pollInterval, updatedAgoLabel } from "./config";

describe("polling policy", () => {
  it("uses a positive poll cadence by default", () => {
    expect(BOARD_POLL_MS).toBeGreaterThan(0);
    expect(pollInterval(false)).toBe(BOARD_POLL_MS);
  });

  it("pauses polling while in error state (does not hammer a down core)", () => {
    expect(pollInterval(true)).toBe(false);
  });

  it("honours a custom cadence", () => {
    expect(pollInterval(false, 5000)).toBe(5000);
    expect(pollInterval(true, 5000)).toBe(false);
  });
});

describe("updatedAgoLabel", () => {
  it("formats seconds since last update", () => {
    expect(updatedAgoLabel(0, 1000)).toBe("never");
    expect(updatedAgoLabel(10_000, 10_500)).toBe("just now");
    expect(updatedAgoLabel(10_000, 13_000)).toBe("3s ago");
  });
});
