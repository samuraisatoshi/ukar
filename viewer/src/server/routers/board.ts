/**
 * board.* tRPC router — read-only view of the ukar-core kanban board.
 *
 * Forwards to ukar-core `POST /tools/kanban.board-view` and reshapes the core's
 * PascalCase payload into a stable, camelCase viewer DTO validated with zod.
 * No business logic lives here — column ordering, WIP limits and card contents
 * all come from the core.
 *
 * Server-only (imported only by the appRouter / route handler).
 */

import "server-only";
import { z } from "zod";
import { publicProcedure, router, coreErrorToTRPC } from "../trpc";

// --- Core payload schema (PascalCase, lenient) ------------------------------

const coreCardSchema = z
  .object({
    ID: z.string(),
    Title: z.string(),
    Description: z.string().optional().default(""),
    Status: z.string(),
    Priority: z.string(),
    EpicID: z.string().optional().default(""),
    SprintID: z.string().optional().default(""),
    Agent: z.string().optional().default(""),
  })
  .passthrough();

const coreColumnSchema = z
  .object({
    Status: z.string(),
    Title: z.string(),
    Limit: z.number().optional().default(0),
    Cards: z.array(coreCardSchema).nullable().optional(),
  })
  .passthrough();

const coreBoardSchema = z
  .object({
    Workspace: z.string().optional().default(""),
    Columns: z.array(coreColumnSchema).nullable().optional(),
  })
  .passthrough();

// --- Viewer DTO (camelCase, stable) -----------------------------------------

export interface BoardCardDTO {
  id: string;
  title: string;
  status: string;
  priority: string;
  epicId: string;
  sprintId: string;
  agent: string;
}

export interface BoardColumnDTO {
  status: string;
  title: string;
  /** WIP cap; 0 means unlimited. */
  limit: number;
  count: number;
  cards: BoardCardDTO[];
}

export interface BoardDTO {
  workspace: string;
  columns: BoardColumnDTO[];
}

/** Reshapes a validated core board payload into the viewer DTO. */
export function toBoardDTO(raw: unknown): BoardDTO {
  const core = coreBoardSchema.parse(raw);
  const columns = (core.Columns ?? []).map((col): BoardColumnDTO => {
    const cards = (col.Cards ?? []).map((c): BoardCardDTO => ({
      id: c.ID,
      title: c.Title,
      status: c.Status,
      priority: c.Priority,
      epicId: c.EpicID,
      sprintId: c.SprintID,
      agent: c.Agent,
    }));
    return {
      status: col.Status,
      title: col.Title,
      limit: col.Limit,
      count: cards.length,
      cards,
    };
  });
  return { workspace: core.Workspace, columns };
}

// --- Router -----------------------------------------------------------------

export const boardRouter = router({
  /** board.view — the full board, optionally including terminal cards. */
  view: publicProcedure
    .input(z.object({ includeDone: z.boolean().default(false) }).optional())
    .query(async ({ ctx, input }) => {
      try {
        const raw = await ctx.core.callTool("kanban.board-view", {
          include_done: input?.includeDone ?? false,
        });
        return toBoardDTO(raw);
      } catch (err) {
        throw coreErrorToTRPC(err);
      }
    }),
});
