/**
 * deploy.* tRPC router — read-only view of the ukar-core deploy context.
 *
 * Forwards to ukar-core deploy tools and reshapes their PascalCase payloads into
 * stable camelCase DTOs. Read-only: no promote/rollback/gate mutations are
 * exposed here. Secrets are masked by the core; the viewer deliberately maps
 * only non-sensitive fields (service/env, never env-var values).
 *
 * Server-only.
 */

import "server-only";
import { z } from "zod";
import { publicProcedure, router, coreErrorToTRPC } from "../trpc";

// --- Core payload schemas (PascalCase, lenient) -----------------------------

const corePipelineSchema = z
  .object({
    ID: z.string(),
    Service: z.string().optional().default(""),
    Env: z.string().optional().default(""),
    Status: z.string().optional().default(""),
    Stage: z.string().optional().default(""),
    Version: z.string().optional().default(""),
    History: z
      .array(
        z
          .object({
            Status: z.string().optional().default(""),
            Stage: z.string().optional().default(""),
            At: z.string().optional().default(""),
            Note: z.string().optional().default(""),
          })
          .passthrough(),
      )
      .nullable()
      .optional(),
  })
  .passthrough();

const coreGateSchema = z
  .object({
    Stage: z.string().optional().default(""),
    Name: z.string().optional().default(""),
    Status: z.string().optional().default(""),
    Evidence: z.string().optional().default(""),
  })
  .passthrough();

// Only service/env are read from manifests — never env-var/secret values.
const coreManifestSchema = z
  .object({ Service: z.string().optional().default(""), Env: z.string().optional().default("") })
  .passthrough();

// --- Viewer DTOs (camelCase, stable) ----------------------------------------

export interface PipelineEventDTO {
  status: string;
  stage: string;
  at: string;
  note: string;
}

export interface GateDTO {
  stage: string;
  name: string;
  status: string;
  evidence: string;
}

export interface PipelineDTO {
  id: string;
  service: string;
  env: string;
  status: string;
  stage: string;
  version: string;
  history: PipelineEventDTO[];
  gates: GateDTO[];
}

export interface ManifestRefDTO {
  service: string;
  env: string;
}

/** Reshapes a core pipeline-status payload + gate list into the viewer DTO. */
export function toPipelineDTO(rawPipeline: unknown, rawGates: unknown): PipelineDTO {
  const p = corePipelineSchema.parse(rawPipeline);
  const gates = z.array(coreGateSchema).nullable().optional().parse(rawGates) ?? [];
  return {
    id: p.ID,
    service: p.Service,
    env: p.Env,
    status: p.Status,
    stage: p.Stage,
    version: p.Version,
    history: (p.History ?? []).map((e) => ({
      status: e.Status,
      stage: e.Stage,
      at: e.At,
      note: e.Note,
    })),
    gates: gates.map((g) => ({ stage: g.Stage, name: g.Name, status: g.Status, evidence: g.Evidence })),
  };
}

/** Maps a core manifest list into slim service/env refs (no secret fields). */
export function toManifestRefs(raw: unknown): ManifestRefDTO[] {
  const list = z.array(coreManifestSchema).nullable().optional().parse(raw) ?? [];
  return list.map((m) => ({ service: m.Service, env: m.Env }));
}

// --- Router -----------------------------------------------------------------

export const deployRouter = router({
  /** deploy.pipeline — status + history + gates for one pipeline. */
  pipeline: publicProcedure
    .input(z.object({ id: z.string().min(1) }))
    .query(async ({ ctx, input }) => {
      try {
        const [status, gates] = await Promise.all([
          ctx.core.callTool("deploy.pipeline-status", { id: input.id }),
          ctx.core.callTool("deploy.gate-list", { pipeline_id: input.id }),
        ]);
        return toPipelineDTO(status, gates);
      } catch (err) {
        throw coreErrorToTRPC(err);
      }
    }),

  /** deploy.manifests — slim service/env discovery list. */
  manifests: publicProcedure
    .input(z.object({ env: z.string().optional() }).optional())
    .query(async ({ ctx, input }) => {
      try {
        const raw = await ctx.core.callTool("deploy.manifest-list", { env: input?.env ?? "" });
        return toManifestRefs(raw);
      } catch (err) {
        throw coreErrorToTRPC(err);
      }
    }),
});
