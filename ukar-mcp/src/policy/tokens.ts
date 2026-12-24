// Token accounting of the contract: characters of the serialized JSON divided by 4.

/** Serialized JSON of a result; undefined serializes as null. */
export function serialize(value: unknown): string {
  return JSON.stringify(value === undefined ? null : value);
}

/** Tokens of a value: ceil(chars of its JSON / 4). */
export function tokensOf(value: unknown): number {
  return Math.ceil(serialize(value).length / 4);
}

/** JSON with sorted object keys, so equal arguments give equal keys. */
export function canonicalJson(value: unknown): string {
  return JSON.stringify(sortKeys(value));
}

function sortKeys(value: unknown): unknown {
  if (Array.isArray(value)) return value.map(sortKeys);
  if (value !== null && typeof value === "object") {
    const out: Record<string, unknown> = {};
    for (const k of Object.keys(value as Record<string, unknown>).sort()) {
      out[k] = sortKeys((value as Record<string, unknown>)[k]);
    }
    return out;
  }
  return value;
}

/** True for a plain JSON object (not an array, not null). */
export function isPlainObject(value: unknown): value is Record<string, unknown> {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}
