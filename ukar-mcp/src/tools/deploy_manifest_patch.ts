/**
 * The ops and the description of deploy.manifest-patch (CD-DEPLOY-MANIFEST-SET-SA, task T03).
 *
 * The core route POST /tools/deploy.manifest-patch (manifest_patch.go) existed, but no MCP tool called it.
 * Split out of deploy.ts: that file stays under the limit of 540 lines.
 */

/** Ops of deploy.manifest-patch. The same list is in the core handler. */
export const MANIFEST_PATCH_OPS = [
  "add-env-var",
  "add-flag",
  "add-iam",
  "add-sa",
  "add-service",
  "remove-env-var",
  "remove-flag",
  "set-sa",
  "remove-sa",
] as const;

/** One short sentence for each fact. An agent reads it before it calls the tool. */
export const MANIFEST_PATCH_DESCRIPTION = [
  "Change one part of a manifest with one op.",
  "The call loads the stored manifest, so the secret references stay as stored.",
  `Ops: ${MANIFEST_PATCH_OPS.join(", ")}.`,
  "The field value is an object.",
  "The op add-env-var takes key, value and secret.",
  "The op add-flag takes name and enabled.",
  "The op add-iam takes member and role.",
  "The op add-service takes name and version.",
  "The op remove-env-var takes key.",
  "The op remove-flag takes name.",
  "The ops add-sa, set-sa and remove-sa take service_account.",
  "The op set-sa leaves exactly one account.",
  "The op remove-sa removes one account.",
  "It answers HTTP 422 when the account is not in the list.",
  "The ops set-sa and remove-sa give the old list and the new list in the object change.",
  "Pass dry_run true with set-sa or remove-sa to see the two lists and write nothing.",
  "A call to set-sa or remove-sa writes an audit entry.",
  "It answers HTTP 503 when the audit trail is not wired.",
  "Use this tool, not manifest-save, to edit a manifest.",
].join(" ");
