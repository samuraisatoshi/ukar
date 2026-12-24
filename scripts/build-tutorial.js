#!/usr/bin/env node
// build-tutorial.js — regenerates docs/tutorial/index.html from index.template.html
// by embedding docs/oracle-guides/*.md as a JSON blob (no runtime fetch, no CORS/file://
// issues, no external markdown lib). Re-run after oracle guides change.
// Usage: node scripts/build-tutorial.js

import { readFileSync, readdirSync, writeFileSync } from 'node:fs';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const SCRIPT_DIR = dirname(fileURLToPath(import.meta.url));
const REPO_ROOT = resolve(SCRIPT_DIR, '..');
const GUIDES_DIR = join(REPO_ROOT, 'docs', 'oracle-guides');
const TEMPLATE_PATH = join(REPO_ROOT, 'docs', 'tutorial', 'index.template.html');
const OUTPUT_PATH = join(REPO_ROOT, 'docs', 'tutorial', 'index.html');

// ── category taxonomy (filename-prefix → human label) ──────────────────────
const CATEGORIES = [
  { label: 'Método & Governança de Fluxo', prefixes: ['card-lifecycle', 'cardtask', 'doing-gate', 'grooming', 'kanban-', 'kb-decision-capture', 'kb-when-to-capture', 'qa-decision', 'review-gate', 'roadmap', 'sidetask', 'sprint', 'squad', 'swarm'] },
  { label: 'Agentes & Comunicação (A2A)', prefixes: ['a2a-', 'agent-'] },
  { label: 'Workspace & Sessão', prefixes: ['context-', 'handoff', 'memory-middleware', 'single-instance-ukar-core', 'workspace'] },
  { label: 'Codebase & Análise', prefixes: ['domainmap-', 'lsp-nav', 'sdd-scaffold', 'file-ops', 'formal-spec'] },
  { label: 'Deploy, IaC & Cloud', prefixes: ['deploy-', 'gcp-ops', 'iac-', 'ibom', 'terraform-ops'] },
  { label: 'Compliance de Infra (ICG)', prefixes: ['icg-'] },
  { label: 'Azure DevOps', prefixes: ['azure-'] },
  { label: 'Dados, RAG & Vault', prefixes: ['data-', 'rag-', 'vault-ops'] },
  { label: 'Sistema & Operações', prefixes: ['async-task', 'config-ops', 'credential', 'envset', 'go-binary-service-registration', 'ollama-reasoning-for-json-extraction', 'pty-session', 'recovery-mode', 'runbook', 'system-bash', 'system-lifecycle', 'ukar-install-no-npm'] },
  { label: 'Segurança', prefixes: ['rbac-policy'] },
  { label: 'Meta & Referência', prefixes: ['mcp-routing', 'output-policy', 'errors-reference', 'reflexion', 'token-tracking'] },
];

function categorize(slug) {
  for (const cat of CATEGORIES) {
    if (cat.prefixes.some((p) => slug.startsWith(p))) return cat.label;
  }
  return 'Meta & Referência';
}

// ── frontmatter extraction (handles both `---`-delimited and bare-line styles) ──
function splitFrontmatter(raw) {
  const lines = raw.replace(/\r\n/g, '\n').split('\n');
  if (lines[0].trim() === '---') {
    const end = lines.indexOf('---', 1);
    if (end !== -1) {
      return { fmLines: lines.slice(1, end), body: lines.slice(end + 1).join('\n').trim() };
    }
  }
  // bare style: consume leading `key: value` lines until first heading
  let i = 0;
  while (i < lines.length && !/^#{1,4}\s/.test(lines[i])) i++;
  return { fmLines: lines.slice(0, i), body: lines.slice(i).join('\n').trim() };
}

function parseFrontmatter(fmLines) {
  const fm = {};
  for (const line of fmLines) {
    const m = line.match(/^([a-zA-Z_]+):\s*(.*)$/);
    if (!m) continue;
    const key = m[1];
    let val = m[2].trim();
    if (val.startsWith('[') && val.endsWith(']')) {
      fm[key] = val.slice(1, -1).split(',').map((s) => s.trim().replace(/^"|"$/g, '')).filter(Boolean);
    } else {
      fm[key] = val.replace(/^"|"$/g, '');
    }
  }
  return fm;
}

function titleFromSlug(slug) {
  return slug.replace(/-/g, ' ').replace(/\b\w/g, (c) => c.toUpperCase());
}

function buildGuides() {
  const files = readdirSync(GUIDES_DIR).filter((f) => f.endsWith('.md')).sort();
  return files.map((file) => {
    const slug = file.replace(/\.md$/, '');
    const raw = readFileSync(join(GUIDES_DIR, file), 'utf8');
    const { fmLines, body } = splitFrontmatter(raw);
    const fm = parseFrontmatter(fmLines);
    return {
      slug,
      title: (fm.title || titleFromSlug(slug)).replace(/^"|"$/g, ''),
      domain: fm.domain || '',
      tags: fm.tags || [],
      category: categorize(slug),
      body,
    };
  });
}

function main() {
  const guides = buildGuides();
  const template = readFileSync(TEMPLATE_PATH, 'utf8');
  const json = JSON.stringify(guides);
  const marker = /\/\*__UKAR_ORACLE_GUIDES__\*\/\[\]\/\*__END_UKAR_ORACLE_GUIDES__\*\//;
  if (!marker.test(template)) {
    throw new Error('Marker /*__UKAR_ORACLE_GUIDES__*/[]/*__END_UKAR_ORACLE_GUIDES__*/ not found in template.');
  }
  // Use a replacer function, not a string: a string replacement would let $`, $', $&
  // in the JSON (guide text contains literal `$` in regex examples) trigger special
  // String.replace substitution patterns and corrupt the output.
  const output = template.replace(marker, () => json);
  writeFileSync(OUTPUT_PATH, output, 'utf8');
  console.log(`[build-tutorial] ${guides.length} guides embedded → ${OUTPUT_PATH}`);
}

main();
