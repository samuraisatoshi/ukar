import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { SwarmFeed, type EventSourceLike, type SwarmFeedState } from "./swarmFeed";

/** A controllable fake EventSource that records its url and lets tests fire events. */
class FakeSource implements EventSourceLike {
  onopen: ((ev: unknown) => void) | null = null;
  onmessage: ((ev: { data: string }) => void) | null = null;
  onerror: ((ev: unknown) => void) | null = null;
  closed = false;
  constructor(readonly url: string) {
    FakeSource.created.push(this);
  }
  close(): void {
    this.closed = true;
  }
  static created: FakeSource[] = [];
  static reset(): void {
    FakeSource.created = [];
  }
}

function makeFeed(snapshot: Record<string, unknown>) {
  const states: SwarmFeedState[] = [];
  const feed = new SwarmFeed({
    fetchSnapshot: async () => snapshot,
    createSource: (workerId) => new FakeSource(workerId),
    now: () => 1000,
    onChange: (s) => states.push(s),
    reconnectMs: 2000,
  });
  return { feed, states, latest: () => states[states.length - 1] };
}

beforeEach(() => {
  FakeSource.reset();
  vi.useFakeTimers();
});
afterEach(() => {
  vi.useRealTimers();
});

describe("SwarmFeed.start", () => {
  it("seeds workers from the snapshot and opens one source each", async () => {
    const { feed, latest } = makeFeed({ w1: "idle", w2: "active" });
    await feed.start();

    expect(Object.keys(latest().workers).sort()).toEqual(["w1", "w2"]);
    expect(FakeSource.created.map((s) => s.url).sort()).toEqual(["w1", "w2"]);
    feed.stop();
  });
});

describe("SwarmFeed — AC1: UI updates on received event without reload", () => {
  it("folds an incoming event into the worker's status and goes live", async () => {
    const { feed, latest } = makeFeed({ w1: "idle" });
    await feed.start();

    const src = FakeSource.created[0]!;
    src.onopen?.(null);
    expect(latest().connection).toBe("live");

    src.onmessage?.({
      data: JSON.stringify({ id: "e1", workerId: "w1", at: 1500, kind: "worker-blocked", reason: "wip" }),
    });

    expect(latest().workers["w1"]).toMatchObject({ status: "blocked", detail: "wip" });
    feed.stop();
  });

  it("ignores a malformed frame instead of crashing the feed", async () => {
    const { feed, latest } = makeFeed({ w1: "idle" });
    await feed.start();
    const before = latest().workers["w1"];
    FakeSource.created[0]!.onmessage?.({ data: "not json{" });
    expect(latest().workers["w1"]).toEqual(before);
    feed.stop();
  });
});

describe("SwarmFeed — AC2: reconnect after 2s on disconnect", () => {
  it("opens a fresh source 2s after the stream errors", async () => {
    const { feed, latest } = makeFeed({ w1: "active" });
    await feed.start();
    expect(FakeSource.created).toHaveLength(1);

    FakeSource.created[0]!.onerror?.(null);
    expect(FakeSource.created[0]!.closed).toBe(true);
    expect(latest().connection).toBe("reconnecting");

    vi.advanceTimersByTime(1999);
    expect(FakeSource.created).toHaveLength(1); // not yet

    vi.advanceTimersByTime(1);
    expect(FakeSource.created).toHaveLength(2); // reconnected
    expect(FakeSource.created[1]!.url).toBe("w1");
    feed.stop();
  });

  it("does not reconnect after stop()", async () => {
    const { feed } = makeFeed({ w1: "active" });
    await feed.start();
    FakeSource.created[0]!.onerror?.(null);
    feed.stop();
    vi.advanceTimersByTime(5000);
    expect(FakeSource.created).toHaveLength(1);
  });
});
