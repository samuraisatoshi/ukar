/**
 * Shell-command parsing helpers shared by scripts/lib/ukar-policy.js.
 * Extracted (CD-GUARDRAIL-NATIVE-TOOL-REDIRECT) purely to keep ukar-policy.js
 * under the 550-LOC governance limit — no behavior change versus the code
 * that used to live there, except commandSkeleton gaining an option.
 */

// SHELL_TOOLS: toda ferramenta que executa comando — nativa ou MCP. Uma
// policy que cobre só "Bash" é contornável trocando de ferramenta.
export const SHELL_TOOLS = new Set([
  "Bash",
  "mcp__ukar-system__system_bash",
  "mcp__ukar-system__system_bash-async",
  "mcp__ukar-system__pty_session-start",
  "mcp__ukar-system__pty_session-write",
]);

// getShellText concatena os campos por onde um comando pode chegar nessas
// ferramentas (command, prompt, data/input do PTY).
export function getShellText(args) {
  const parts = [args?.command, args?.prompt, args?.data, args?.input]
    .filter((v) => typeof v === "string" && v.trim() !== "");
  return parts.length > 0 ? parts.join("\n") : null;
}

// commandSkeleton devolve o comando com o CONTEÚDO de heredocs sempre
// apagado, e — por padrão — também o de literais (aspas simples, duplas,
// crase), substituído por espaços, preservando delimitadores e POSIÇÕES. É o
// que separa comando de texto: sem isso, um ponto-e-vírgula de prosa dentro
// de `git commit -m "…; env var…"` satisfaz a âncora `[;&|]` que existe para
// reconhecer início de comando, e a mensagem é bloqueada como se fosse
// execução.
//
//   git commit -m "…; env var…"  →  git commit -m "               "
//   ls; env                       →  ls; env
//
// Use nas policies cujo alvo é o COMANDO. As de ARGUMENTO (caminho de arquivo
// sensível, .env) precisam do comando CRU — `cat "/path/id_rsa"` tem o alvo
// dentro das aspas, e avaliá-las sobre o esqueleto-com-aspas-apagadas abriria
// um buraco real — mas o CORPO de um heredoc é sempre prosa/dados (nunca a
// invocação em si), então passar `{ blankQuotes: false }` apaga só heredocs e
// preserva aspas: corrige o caso de uma mensagem de commit mencionar, em
// prosa dentro de um heredoc, o nome de um arquivo sensível (ex.: `git commit
// -m "$(cat <<'EOF' … .npmrc … EOF)"`) sem abrir mão de pegar `cat
// "/path/id_rsa"` de verdade.
export function commandSkeleton(cmd, { blankQuotes = true } = {}) {
  if (typeof cmd !== "string" || cmd === "") return cmd;
  const out = cmd.split("");
  const blank = (from, to) => {
    for (let i = from; i < to && i < out.length; i++) {
      if (out[i] !== "\n") out[i] = " ";
    }
  };

  for (let i = 0; i < cmd.length; i++) {
    const c = cmd[i];

    // heredoc: <<EOF … EOF / <<'EOF' / <<-EOF — o corpo é dado, não comando
    const here = /^<<-?\s*(['"]?)([A-Za-z_][A-Za-z0-9_]*)\1/.exec(cmd.slice(i));
    if (here) {
      const tag = here[2];
      const bodyStart = cmd.indexOf("\n", i + here[0].length);
      if (bodyStart >= 0) {
        const endRe = new RegExp(`^[ \\t]*${tag}[ \\t]*$`, "m");
        const rest = cmd.slice(bodyStart + 1);
        const m = endRe.exec(rest);
        const bodyEnd = m ? bodyStart + 1 + m.index : cmd.length;
        blank(bodyStart + 1, bodyEnd);
        i = bodyEnd - 1;
        continue;
      }
    }

    if (blankQuotes && (c === '"' || c === "'" || c === "`")) {
      let j = i + 1;
      while (j < cmd.length) {
        if (c !== "'" && cmd[j] === "\\") { j += 2; continue; }
        if (cmd[j] === c) break;
        j++;
      }
      blank(i + 1, j);
      i = j; // fecha na aspa (ou no fim, se não fechou)
    }
  }
  return out.join("");
}

// findShellCodeFileWrite (CD-GUARDRAIL-BASH-FILE-MUTATION-GAP): best-effort
// detection of a shell/script command that WRITES to a code file — the
// kanban.require-active-cardtask gap this closes. Follows the same dual-view
// idiom as security.block-env-dump: the invoking command is checked on the
// SKELETON (position-accurate, quote/heredoc-blind, avoids matching prose
// inside a commit message), while the actual target path is read off the RAW
// text (it usually lives inside a quoted literal or a heredoc body, which the
// skeleton blanks out — reading the skeleton there would hide the very thing
// being checked). False negatives are acceptable (fail-open is the posture of
// this whole file); a false positive that blocks a legitimate command is not,
// so every sub-pattern requires the real invocation to be present, not just a
// substring match.
export function findShellCodeFileWrite(rawText, codeRe, opts = {}) {
  if (!rawText) return null;
  // interpreterOnly (CD-GUARDRAIL-SHELL-CODE-WRITE-BLOCK): detect ONLY the
  // scripting-interpreter edit forms (python open('w'/'a'), sed/perl/ruby -i)
  // and skip bash-native generation (tee, > redirect). The project deliberately
  // allows `cat > file`/`tee` heredoc generation (file.block-bash-read exempts
  // it), so the write-redirect policy must not block it — the anti-pattern is
  // editing a managed file through a programming interpreter, not generating one
  // with a shell idiom. kanban.require-active-cardtask keeps the default (all).
  const interpreterOnly = opts.interpreterOnly === true;
  const skeleton = commandSkeleton(rawText);
  let m;

  // python3: var = 'path.ext' ... open(var, 'w'/'a') — the reported
  // real-world shape (python3 heredoc assigns the target path to a variable,
  // then overwrites it via open(var, 'w').write(...)). Also covers the
  // literal form open('path.ext', 'w').
  if (/(?:^|[;&|(]\s*|\$\(\s*)python3?\b/.test(skeleton)) {
    const varAssignRe = /\b([A-Za-z_]\w*)\s*=\s*['"]([^'"\n]+)['"]/g;
    const vars = new Map();
    while ((m = varAssignRe.exec(rawText)) !== null) {
      if (codeRe.test(m[2])) vars.set(m[1], m[2]);
    }
    for (const [name, path] of vars) {
      if (new RegExp(`\\bopen\\(\\s*${name}\\s*,\\s*['"][wa]`).test(rawText)) return path;
    }
    const openLiteralRe = /\bopen\(\s*['"]([^'"]+)['"]\s*,\s*['"][wa]/g;
    while ((m = openLiteralRe.exec(rawText)) !== null) {
      if (codeRe.test(m[1])) return m[1];
    }
  }

  // sed -i <path> (in-place edit)
  if (/(?:^|[;&|(]\s*|\$\(\s*)sed\b/.test(skeleton)) {
    // BSD sed (-i '' 's/…/'  <path>) has TWO quoted args before the path
    // (empty backup suffix, then the expression); GNU sed (-i 's/…/' <path>)
    // has only one. Match zero or more, not zero-or-one, to cover both.
    const sedRe = /\bsed\s+-i(?:\.\w*)?\s+(?:['"][^'"]*['"]\s+)*([^\s'"]+)/g;
    while ((m = sedRe.exec(rawText)) !== null) {
      if (codeRe.test(m[1])) return m[1];
    }
  }

  // perl -i / ruby -i (in-place edit): the edited file is an arg. Once the
  // interpreter + -i flag are confirmed, the target is whatever arg matches
  // codeRe — flag tokens (-pe, -ne) and the quoted script never do, and tokens
  // split on quotes so a path inside the s/// expression is not mistaken for it.
  if (/(?:^|[;&|(]\s*|\$\(\s*)(?:perl|ruby)\b/.test(skeleton) && /\s-i(?:\.\w+|'[^']*'|"[^"]*")?(?:\s|$)/.test(rawText)) {
    const tokenRe = /([^\s'"|;&=]+)/g;
    while ((m = tokenRe.exec(rawText)) !== null) {
      if (codeRe.test(m[1])) return m[1];
    }
  }

  // tee <path> and shell redirection > / >> are bash-native GENERATION, not an
  // interpreter edit — skipped under interpreterOnly (the write-redirect policy)
  // so legitimate `cat > doc.md`/`tee` generation is not blocked. Still detected
  // in the default mode (kanban.require-active-cardtask).
  if (!interpreterOnly) {
    // tee <path>
    if (/(?:^|[;&|(]\s*|\$\(\s*)tee\b/.test(skeleton)) {
      const teeRe = /\btee\s+(?:-a\s+)?([^\s|;&'"]+)/g;
      while ((m = teeRe.exec(rawText)) !== null) {
        if (codeRe.test(m[1])) return m[1];
      }
    }

    // shell redirection > / >> — pure syntax, never legitimately inside a
    // quoted string, so the skeleton (operator position preserved, prose
    // blanked) is the correct and safer view for this one.
    const redirectRe = /(?:^|[\s;&|(])>{1,2}\s*([^\s|;&><)]+)/g;
    while ((m = redirectRe.exec(skeleton)) !== null) {
      if (codeRe.test(m[1])) return m[1];
    }
  }

  return null;
}

export const SENSITIVE_FILE_PATTERNS = [
  /\.pem$/, /\.key$/, /\.p12$/, /\.pfx$/, /\.jks$/, /\.keystore$/,
  /\bid_rsa\b/, /\bid_ecdsa\b/, /\bid_ed25519\b/,
  /\bcredentials\.\w+$/, /\bsecrets\.\w+$/,
  /\bservice[-_]?account.*\.json$/, /\.kube\/config$/,
  /\.docker\/config\.json$/, /\.aws\/credentials$/,
  /\.npmrc$/, /\.pypirc$/, /\.netrc$/,
];
