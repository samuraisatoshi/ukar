import { describe, expect, it } from "vitest";
import {
  applyEvent,
  isWorkerStatus,
  seedFromSnapshot,
  statusForKind,
  updatedAgoLabel,
  type SwarmEvent,
  type WorkerState,
} from "./swarm";

function evt(over: Partial<SwarmEvent>): SwarmEvent {
  return { id: "e1", workerId: "w1", at: 1000, kind: "worker-started", ...over };
}

describe("statusForKind", () => {
  it("maps every event kind to the ukar-core target status", () => {
    expect(statusForKind("worker-started")).toBe("active");
    expect(statusForKind("worker-progressed")).toBe("active");
    expect(statusForKind("worker-idled")).toBe("idle");
    expect(statusForKind("worker-blocked")).toBe("blocked");
    expect(statusForKind("worker-completed")).toBe("done");
    expect(statusForKind("worker-failed")).toBe("error");
  });
});

describe("isWorkerStatus", () => {
  it("accepts known statuses and rejects anything else", () => {
    expect(isWorkerStatus("active")).toBe(true);
    expect(isWorkerStatus("running")).toBe(false);
    expect(isWorkerStatus(42)).toBe(false);
  });
});

describe("applyEvent", () => {
  it("derives status from the event kind on first sight", () => {
    const s = applyEvent(undefined, evt({ kind: "worker-blocked", reason: "wip", at: 5 }));
    expect(s).toMatchObject({ id: "w1", status: "blocked", detail: "wip", updatedAt: 5 });
  });

  it("carries over cardRef and detail when an event omits them", () => {
    const prev: WorkerState = {
      id: "w1",
      status: "active",
      cardRef: "CD-9",
      detail: "building…",
      updatedAt: 10,
    };
    const next = applyEvent(prev, evt({ kind: "worker-idled", at: 20 }));
    expect(next).toMatchObject({ status: "idle", cardRef: "CD-9", detail: "building…", updatedAt: 20 });
  });

  it("updates the activity tail on worker-progressed", () => {
    const next = applyEvent(undefined, evt({ kind: "worker-progressed", tail: "step 3", at: 7 }));
    expect(next.status).toBe("active");
    expect(next.detail).toBe("step 3");
  });

  it("never rewinds updatedAt for an out-of-order event", () => {
    const prev: WorkerState = { id: "w1", status: "active", updatedAt: 100 };
    const next = applyEvent(prev, evt({ kind: "worker-progressed", tail: "late", at: 50 }));
    expect(next.updatedAt).toBe(100);
    expect(next.detail).toBe("late");
  });
});

describe("seedFromSnapshot", () => {
  it("builds worker states from a status map", () => {
    const seeded = seedFromSnapshot({ w1: "active", w2: "done" }, 999);
    expect(seeded.w1).toEqual({ id: "w1", status: "active", updatedAt: 999 });
    expect(seeded.w2.status).toBe("done");
  });

  it("skips unknown status values (fail-closed)", () => {
    const seeded = seedFromSnapshot({ w1: "active", bad: "garbage" }, 1);
    expect(Object.keys(seeded)).toEqual(["w1"]);
  });
});

describe("updatedAgoLabel", () => {
  it("formats seconds since the last update", () => {
    expect(updatedAgoLabel(0, 1000)).toBe("never");
    expect(updatedAgoLabel(10_000, 10_500)).toBe("just now");
    expect(updatedAgoLabel(10_000, 13_000)).toBe("3s ago");
  });
});
