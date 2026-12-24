// policy-precision-test.mjs — CD-GUARDRAIL-PROSE-PRECISION.
// As policies de shell precisam distinguir COMANDO de TEXTO. Cada caso abaixo
// aparece nas duas formas quando faz sentido: citado em prosa (deve passar) e
// executado de verdade (deve bloquear).
//
// Rodar: node scripts/hooks/policy-precision-test.mjs
import { evaluatePolicy } from "../lib/ukar-policy.js";

const cwd = process.cwd();
const check = (toolName, args) =>
  evaluatePolicy({ client: "claude-code", toolName, args, cwd }).map((v) => v.id);

// [descrição, tool, args, deve bloquear?]
const cases = [
  // ── prosa: citações que NÃO são execução ─────────────────────────────────
  ['commit citando "; env var"', "Bash", { command: 'git commit -m "a entidade do secret; env var cuja chave existe"' }, false],
  ['commit citando "& env"', "Bash", { command: 'git commit -m "roda o build & env var fica pronta"' }, false],
  ['commit citando printenv', "Bash", { command: 'git commit -m "usa printenv no doc de troubleshooting"' }, false],
  ['commit citando gpg --decrypt', "Bash", { command: 'git commit -m "bloqueia gpg --decrypt e --export-secret-keys"' }, false],
  ['commit citando pass show', "Bash", { command: 'git commit -m "o runbook usa pass show no step 2"' }, false],
  ['commit citando npm publish', "Bash", { command: 'git commit -m "policy que barra npm publish sem aprovacao"' }, false],
  ['commit citando git push --force', "Bash", { command: 'git commit -m "nunca use git push --force nesta branch"' }, false],
  ['commit citando process.env', "Bash", { command: 'git commit -m "node lia process.env direto, agora nao"' }, false],
  ['heredoc de doc citando comando', "Bash", { command: "cat > doc.md <<'EOF'\nrode: gpg --decrypt arquivo.gpg\nEOF" }, false],
  ['grep pelo termo', "Bash", { command: "grep -rn 'pass show' internal" }, false],

  // ── comando real: continua bloqueado ─────────────────────────────────────
  ["env puro", "Bash", { command: "env" }, true],
  ["ls; env", "Bash", { command: "ls; env" }, true],
  ["&& env", "Bash", { command: "docker run -e FOO=1 && env" }, true],
  ["printenv", "Bash", { command: "printenv" }, true],
  ["node process.env", "Bash", { command: 'node -e "console.log(process.env)"' }, true],
  ["pass show", "Bash", { command: "pass show acme-api/prod/db-password" }, true],
  ["pass show em pipe", "Bash", { command: "pass show acme-api/prod/x | gcloud secrets versions add y --data-file=-" }, true],
  ["gpg --decrypt", "Bash", { command: "gpg --decrypt file.gpg" }, true],
  ["gpg --export-secret-keys", "Bash", { command: "gpg --export-secret-keys 78A5" }, true],
  ["publish de pacote", "Bash", { command: "npm publish --access public" }, true],
  ["force push", "Bash", { command: "git push --force origin dev" }, true],
  ["via MCP system_bash", "mcp__ukar-system__system_bash", { command: "pass show acme-api/prod/x" }, true],
  ["via PTY write", "mcp__ukar-system__pty_session-write", { data: "pass show acme-api/prod/x\n" }, true],

  // ── não-regressão de SEGURANÇA: alvo é o ARGUMENTO, dentro das aspas ─────
  ['cat "/path/id_rsa"', "Bash", { command: 'cat "/Users/x/.ssh/id_rsa"' }, true],
  ["cat id_rsa sem aspas", "Bash", { command: "cat /Users/x/.ssh/id_rsa" }, true],
  ['grep em ".env"', "Bash", { command: 'grep SECRET ".env"' }, true],
  ["source .env", "Bash", { command: "source .env" }, true],
  ['base64 de credentials.json', "Bash", { command: 'base64 "/Users/x/credentials.json"' }, true],
  ["Read de arquivo sensível", "Read", { file_path: "/Users/x/.ssh/id_ed25519" }, true],

  // ── CD-GOV-POLICY-UKAR-RUN-LOGS: log de runbook run, prosa vs leitura real ──
  ['commit citando cat de log de runbook', "Bash", { command: 'git commit -m "nunca use cat em /Users/x/.ukar/runbook-runs/r/step-0.log"' }, false],
  ["cat de step log de runbook", "Bash", { command: "cat /Users/x/.ukar/runbook-runs/r/step-0.log" }, true],
  ["tail de step log de runbook", "Bash", { command: "tail -n 40 ~/.ukar/runbook-runs/r/step-3.log" }, true],
  ["Read de step log de runbook", "Read", { file_path: "/Users/x/.ukar/runbook-runs/r/step-3.log" }, true],
];

let failures = 0;
for (const [desc, tool, args, want] of cases) {
  const ids = check(tool, args);
  const got = ids.length > 0;
  const ok = got === want;
  if (!ok) failures++;
  const detail = ids.length ? "  → " + ids.join(",") : "";
  console.log(`${ok ? "PASS" : "FAIL"}  ${want ? "bloq " : "livre"}  ${desc}${detail}`);
}
console.log(failures === 0 ? `\nTODOS OS ${cases.length} CASOS OK` : `\n${failures} CASO(S) FALHOU(RAM)`);
process.exit(failures === 0 ? 0 : 1);
