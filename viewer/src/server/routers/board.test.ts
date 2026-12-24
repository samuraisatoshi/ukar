import { describe, expect, it, vi } from "vitest";
import { TRPCError } from "@trpc/server";
import { appRouter } from "./_app";
import { toBoardDTO } from "./board";
import { CoreClient, CoreError } from "../coreClient";

// A representative ukar-core board-view payload (PascalCase, as Go marshals it).
const CORE_PAYLOAD = {
  Workspace: "UKAR",
  Columns: [
    {
      Status: "doing",
      Title: "Doing",
      Limit: 2,
      Cards: [
        {
          ID: "CD-076",
          Title: "Viewer tRPC server",
          Description: "[[CD-076]]",
          Status: "doing",
          Priority: "high",
          EpicID: "EP-007",
          SprintID: "SP-010",
          Agent: "claude-opus-ukar",
        },
      ],
    },
    { Status: "ready", Title: "Ready", Limit: 0, Cards: null },
  ],
};

describe("toBoardDTO", () => {
  it("maps PascalCase core payload to camelCase DTO with counts", () => {
    const dto = toBoardDTO(CORE_PAYLOAD);
    expect(dto.workspace).toBe("UKAR");
    expect(dto.columns).toHaveLength(2);
    const doing = dto.columns[0]!;
    expect(doing).toMatchObject({ status: "doing", title: "Doing", limit: 2, count: 1 });
    expect(doing.cards[0]).toEqual({
      id: "CD-076",
      title: "Viewer tRPC server",
      status: "doing",
      priority: "high",
      epicId: "EP-007",
      sprintId: "SP-010",
      agent: "claude-opus-ukar",
    });
    // null Cards becomes an empty list, not a crash.
    expect(dto.columns[1]!.cards).toEqual([]);
    expect(dto.columns[1]!.count).toBe(0);
  });
});

describe("board.view procedure", () => {
  it("returns the mapped DTO from a mocked coreClient", async () => {
    const core = new CoreClient("http://core:8080");
    vi.spyOn(core, "callTool").mockResolvedValue(CORE_PAYLOAD);

    const caller = appRouter.createCaller({ core });
    const dto = await caller.board.view({ includeDone: false });
    expect(dto.columns[0]!.cards[0]!.id).toBe("CD-076");
  });

  it("propagates a coreClient error as a tRPC error (NOT_FOUND from 404)", async () => {
    const core = new CoreClient("http://core:8080");
    vi.spyOn(core, "callTool").mockRejectedValue(new CoreError(404, "board not found"));

    const caller = appRouter.createCaller({ core });
    const err = await caller.board.view().catch((e: unknown) => e);
    expect(err).toBeInstanceOf(TRPCError);
    expect((err as TRPCError).code).toBe("NOT_FOUND");
    expect((err as TRPCError).message).toBe("board not found");
  });

  it("maps a transport failure (status 0) to INTERNAL_SERVER_ERROR", async () => {
    const core = new CoreClient("http://core:8080");
    vi.spyOn(core, "callTool").mockRejectedValue(new CoreError(0, "ukar-core unreachable"));

    const caller = appRouter.createCaller({ core });
    const err = await caller.board.view().catch((e: unknown) => e);
    expect((err as TRPCError).code).toBe("INTERNAL_SERVER_ERROR");
  });
});
