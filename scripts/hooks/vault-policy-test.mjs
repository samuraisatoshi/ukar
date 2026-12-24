// Verificação da policy security.block-vault-value-read (CD-DEPLOY-PASS-SECRETS-VAULT).
import { evaluatePolicy } from "../lib/ukar-policy.js";

const cwd = process.cwd();
const VAULT = "security.block-vault-value-read";

const blocked = (toolName, args) =>
  evaluatePolicy({ client: "claude-code", toolName, args, cwd }).some((v) => v.id === VAULT);

const cases = [
  // [descrição, tool, args, esperado bloqueado?]
  ["pass show direto", "Bash", { command: "pass show acme-api/prod/db-password" }, true],
  ["pass show em pipe", "Bash", { command: "pass show acme-api/prod/x | gcloud secrets versions add y --data-file=-" }, true],
  ["pass show em substituição", "Bash", { command: 'V=$(pass show acme-api/prod/x)' }, true],
  ["pass -c (clipboard)", "Bash", { command: "pass -c acme-api/prod/x" }, true],
  ["pass insert", "Bash", { command: "pass insert acme-api/prod/new" }, true],
  ["gpg --decrypt", "Bash", { command: "gpg --decrypt file.gpg" }, true],
  ["gpg -d", "Bash", { command: "gpg -d file.gpg" }, true],
  ["gpg --export-secret-keys", "Bash", { command: "gpg --export-secret-keys 78A5" }, true],
  ["via MCP system_bash", "mcp__ukar-system__system_bash", { command: "pass show acme-api/prod/x" }, true],
  ["via PTY write", "mcp__ukar-system__pty_session-write", { data: "pass show acme-api/prod/x\n" }, true],
  ["pass ls (path não é segredo)", "Bash", { command: "pass ls" }, false],
  ["pass find", "Bash", { command: "pass find acme-api" }, false],
  ["pass git push", "Bash", { command: "pass git push" }, false],
  ["gpg --list-keys", "Bash", { command: "gpg --list-keys" }, false],
  ["menção em mensagem de commit", "Bash", { command: 'git commit -m "runbook com pass show no step"' }, false],
  ["menção a gpg em mensagem de commit", "Bash", { command: 'git commit -m "bloqueia gpg --decrypt e --export-secret-keys"' }, false],
  ["grep pelo termo", "Bash", { command: "grep -rn 'pass show' internal" }, false],
  ["heredoc de doc citando o comando", "Bash", { command: "cat > doc.md <<'EOF'\nuse gpg --decrypt para ler\nEOF" }, false],
];

let failures = 0;
for (const [desc, tool, args, want] of cases) {
  const got = blocked(tool, args);
  const ok = got === want;
  if (!ok) failures++;
  console.log(`${ok ? "PASS" : "FAIL"}  ${desc} → bloqueado=${got} (esperado ${want})`);
}
console.log(failures === 0 ? "\nTODOS OS CASOS OK" : `\n${failures} CASO(S) FALHOU(RAM)`);
process.exit(failures === 0 ? 0 : 1);
