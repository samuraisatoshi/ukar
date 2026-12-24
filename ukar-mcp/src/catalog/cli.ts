/**
 * CLI entrypoint for regenerating internal/infra/mcphttp/catalog/tool-catalog.json.
 */

import { mkdirSync, writeFileSync } from "node:fs";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { buildCatalog, serializeCatalog } from "./exporter.js";

const here = dirname(fileURLToPath(import.meta.url));
const repoRoot = resolve(here, "..", "..", "..");
const outPath = process.argv[2]
  ? resolve(process.argv[2])
  : resolve(repoRoot, "internal", "infra", "mcphttp", "catalog", "tool-catalog.json");

const catalog = buildCatalog();
mkdirSync(dirname(outPath), { recursive: true });
writeFileSync(outPath, serializeCatalog(catalog), "utf8");
const totalTools = Object.keys(catalog.tools).length;
const totalOverrides = Object.values(catalog.profile_overrides).reduce(
  (acc, m) => acc + Object.keys(m).length,
  0,
);
process.stdout.write(
  `Wrote ${outPath} (${Object.keys(catalog.profiles).length} profiles, ${totalTools} tools, ${totalOverrides} overrides)\n`,
);
