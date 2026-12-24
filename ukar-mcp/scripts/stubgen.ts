/**
 * EP-071 W1 — pure JSON-Schema→TS stub rendering (no IO, no node builtins).
 *
 * Extracted from gen-stubs.ts so the rendering logic is unit-testable. Covers
 * the subset of JSON Schema the MCP surface actually emits: object/string/
 * number/integer/boolean/null/array/enum/const/record/union and the
 * type-as-array nullable form (e.g. type: ["string","null"]).
 */

export interface JsonSchema {
  type?: string | string[];
  description?: string;
  properties?: Record<string, JsonSchema>;
  required?: string[];
  items?: JsonSchema;
  enum?: unknown[];
  const?: unknown;
  anyOf?: JsonSchema[];
  oneOf?: JsonSchema[];
  additionalProperties?: boolean | JsonSchema;
}

/** Render a single type expression from a JSON Schema node. */
export function tsType(schema: JsonSchema, indent: string): string {
  if (schema.enum && schema.enum.length > 0) {
    return schema.enum.map((v) => JSON.stringify(v)).join(" | ");
  }
  if (schema.const !== undefined) return JSON.stringify(schema.const);
  const variants = schema.anyOf ?? schema.oneOf;
  if (variants && variants.length > 0) {
    const parts = [...new Set(variants.map((v) => tsType(v, indent)))];
    return parts.join(" | ");
  }
  // Nullable / multi-type form: type: ["string","null"] → string | null.
  if (Array.isArray(schema.type)) {
    const parts = [
      ...new Set(
        schema.type.map((t) => scalarType({ ...schema, type: t, enum: undefined, const: undefined, anyOf: undefined, oneOf: undefined }, indent)),
      ),
    ];
    return parts.join(" | ");
  }
  return scalarType(schema, indent);
}

/** Render a single concrete (non-union) type by its `type` keyword. */
function scalarType(schema: JsonSchema, indent: string): string {
  const t = Array.isArray(schema.type) ? schema.type[0] : schema.type;
  switch (t) {
    case "string":
      return "string";
    case "number":
    case "integer":
      return "number";
    case "boolean":
      return "boolean";
    case "null":
      return "null";
    case "array":
      return `${schema.items ? tsType(schema.items, indent) : "unknown"}[]`;
    case "object": {
      if (schema.properties && Object.keys(schema.properties).length > 0) {
        return renderObject(schema, indent);
      }
      if (schema.additionalProperties && typeof schema.additionalProperties === "object") {
        return `Record<string, ${tsType(schema.additionalProperties, indent)}>`;
      }
      return "Record<string, unknown>";
    }
    default:
      return "unknown";
  }
}

/** Render an inline/object type with its properties, JSDoc per field. */
export function renderObject(schema: JsonSchema, indent: string): string {
  const props = schema.properties ?? {};
  const required = new Set(schema.required ?? []);
  const inner = indent + "  ";
  const lines: string[] = ["{"];
  for (const [key, prop] of Object.entries(props)) {
    if (prop.description) {
      lines.push(`${inner}/** ${prop.description.replace(/\*\//g, "*\\/")} */`);
    }
    const opt = required.has(key) ? "" : "?";
    const safeKey = /^[A-Za-z_$][A-Za-z0-9_$]*$/.test(key) ? key : JSON.stringify(key);
    lines.push(`${inner}${safeKey}${opt}: ${tsType(prop, inner)};`);
  }
  lines.push(`${indent}}`);
  return lines.join("\n");
}

/** Filesystem-safe base name for a tool (dots/dashes → underscore). */
export function sanitizeFile(name: string): string {
  return name.replace(/[^A-Za-z0-9]+/g, "_");
}

/** Full source of a single tool stub file. */
export function stubSource(server: string, name: string, description: string, schema: JsonSchema): string {
  const hasProps = Boolean(schema.properties && Object.keys(schema.properties).length > 0);
  const header = [
    "// AUTO-GENERATED — EP-071 W1 stub catalog. Do not edit by hand.",
    `// Server: ${server}  Tool: ${name}`,
    "// Regenerate: tsx scripts/gen-stubs.ts",
    "",
    `export const toolName = ${JSON.stringify(name)} as const;`,
    "",
  ];
  const desc = description ? `/** ${description.replace(/\*\//g, "*\\/")} */\n` : "";
  // No-arg tools use a type alias (an empty `interface` trips no-empty-object-type).
  const inputDecl = hasProps
    ? `${desc}export interface Input ${renderObject(schema, "")}`
    : `${desc}export type Input = Record<string, never>;`;
  const body = [
    inputDecl,
    "",
    "// ukar-core returns an opaque JSON payload (MCP CallToolResult text); typed as",
    "// unknown until output schemas exist (EP-071 W2+).",
    "export type Output = unknown;",
    "",
    "export type Fn = (input: Input) => Promise<Output>;",
    "",
  ];
  return header.join("\n") + body.join("\n");
}
