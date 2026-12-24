/**
 * The description of deploy.manifest-retire (CD-DEPLOY-MANIFEST-RETIRE, task T03).
 *
 * The core route POST /tools/deploy.manifest-retire (manifest_retire.go) does the work. This file keeps the text apart,
 * so deploy.ts stays under the limit of 540 lines. Spec: 11-Domain-Reference/CD-DEPLOY-MANIFEST-RETIRE-spec.
 */

/** Limit of the reason, in bytes. The same number is MaxRetireReasonLength in the core. */
export const MANIFEST_RETIRE_REASON_MAX_BYTES = 500;

/** One short sentence for each fact. An agent reads it before it calls the tool. */
export const MANIFEST_RETIRE_DESCRIPTION = [
  "Retire a stale manifest.",
  "The call runs four steps in this order: archive, delete-manifest, remove-entity, audit.",
  "The archive step saves a copy of the manifest in a table that nobody can change.",
  "The copy keeps the secret references as stored.",
  "The remove-entity step removes the graph entity of the service and the edges of that entity.",
  "The entities of the secrets stay.",
  "The field entity_ids lists each entity that the call removes.",
  "A static site can have a hosting-site entity and an older service entity: the call removes both.",
  "The graph does not make the entity again, because the manifest is gone.",
  `The field reason is required and has 1 to ${MANIFEST_RETIRE_REASON_MAX_BYTES} bytes.`,
  "It answers HTTP 422 when the reason is empty or too long.",
  "It answers HTTP 404 when the manifest does not exist.",
  "Pass dry_run true to see the steps, the entity and the edges, and write nothing.",
  "The dry run needs the same authority as a real call.",
  "It answers HTTP 503 when the archive, the graph or the audit trail is not wired.",
  "The call changes nothing in that case.",
  "It answers HTTP 409 when a step fails.",
  "The text of the 409 says which step stopped and what is left.",
  "The call does not undo a step that ran.",
  "After a stop at remove-entity, the manifest is gone and the entity stays: remove the entity with icg.entity-delete.",
  "The field audit_recorded is false when the audit entry could not be written.",
  "The retire stays in that case.",
].join(" ");

