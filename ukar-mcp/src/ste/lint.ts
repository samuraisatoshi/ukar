// ASD-STE100 sentence lint as UKAR applies it (card CD-UKAR-STE100-DEFAULT).
// The Go twin is internal/domain/ste/lint.go. Both pass internal/domain/ste/testdata/vectors.json.
// Pure: no I/O and no dependency.

export const PROCEDURE_LIMIT = 20;
export const DESCRIPTION_LIMIT = 25;

export type Kind = "procedure" | "description";
export type Reason = "too-long" | "portuguese";

export interface Sentence {
  text: string;
  words: number;
  kind: Kind;
}

export interface Violation {
  index: number;
  reason: Reason;
}

export interface Report {
  sentences: Sentence[];
  violations: Violation[];
  ok: boolean;
}

/** Splits text into sentences, checks each one, and reports the broken rules. */
export function lint(text: string): Report {
  const sentences: Sentence[] = [];
  const violations: Violation[] = [];
  splitSentences(text).forEach((s, index) => {
    const sen: Sentence = { text: s, words: countWords(s), kind: kindOf(s) };
    sentences.push(sen);
    if (sen.words > limitOf(sen.kind)) violations.push({ index, reason: "too-long" });
    if (isPortuguese(s)) violations.push({ index, reason: "portuguese" });
  });
  return { sentences, violations, ok: violations.length === 0 };
}

export function limitOf(kind: Kind): number {
  return kind === "procedure" ? PROCEDURE_LIMIT : DESCRIPTION_LIMIT;
}

const PROTECTED_SPACE = "\u0001";

/** Replaces the spaces inside a backtick span, so a code span is one word. */
function protectSpans(line: string): string {
  let out = "";
  let inSpan = false;
  for (const ch of line) {
    if (ch === "`") {
      inSpan = !inSpan;
      out += ch;
    } else if (inSpan && (ch === " " || ch === "\t")) {
      out += PROTECTED_SPACE;
    } else {
      out += ch;
    }
  }
  return out;
}

const restoreSpans = (s: string): string => s.split(PROTECTED_SPACE).join(" ");
const fields = (s: string): string[] => s.split(/\s+/).filter((t) => t !== "");
const hasWord = (s: string): boolean => /[\p{L}\p{N}]/u.test(s);

/** Counts the words of one sentence. A hyphenated word, an acronym, a path, a code identifier and a code span count as one word. */
export function countWords(s: string): number {
  return fields(protectSpans(s)).filter(hasWord).length;
}

/** A sentence ends at . ! or ? followed by a space or a new line. A list item is one sentence. Fenced code, headings and table rows are skipped. */
export function splitSentences(text: string): string[] {
  return parseText(text).sentences;
}

/** A run of prose lines: the index of its first sentence and its count of sentences. A list item is not a paragraph. */
export interface Paragraph {
  start: number;
  count: number;
}

/** Splits text into sentences, and tells which sentences make a paragraph. */
export function parseText(text: string): { sentences: string[]; paragraphs: Paragraph[] } {
  const out: string[] = [];
  const paragraphs: Paragraph[] = [];
  let para: string[] = [];
  const flush = (): void => {
    const ss = splitParagraph(para.join(" "));
    if (ss.length > 0) paragraphs.push({ start: out.length, count: ss.length });
    out.push(...ss);
    para = [];
  };
  let inFence = false;
  for (const raw of text.replace(/\r\n/g, "\n").split("\n")) {
    const line = raw.trim();
    if (line.startsWith("```")) {
      flush();
      inFence = !inFence;
    } else if (inFence) {
      continue;
    } else if (line === "" || line.startsWith("#") || line.startsWith("|")) {
      flush();
    } else {
      const item = listItem(line);
      if (item !== null) {
        flush();
        if (hasWord(item)) out.push(item);
      } else {
        para.push(protectSpans(line));
      }
    }
  }
  flush();
  return { sentences: out, paragraphs };
}

/** The text of a list line (- * • or 1. 1)), or null for other lines. */
function listItem(line: string): string | null {
  for (const m of ["- ", "* ", "• "]) {
    if (line.startsWith(m)) return line.slice(m.length).trim();
  }
  const m = /^[0-9]+[.)] /.exec(line);
  return m ? line.slice(m[0].length).trim() : null;
}

const ABBREVIATIONS = new Set(["e.g", "i.e", "etc", "vs", "cf", "approx"]);

function splitParagraph(p: string): string[] {
  const out: string[] = [];
  let cur: string[] = [];
  const emit = (): void => {
    if (cur.length === 0) return;
    const s = restoreSpans(cur.join(" "));
    if (hasWord(s)) out.push(s);
    cur = [];
  };
  for (const tok of fields(p)) {
    cur.push(tok);
    if (endsSentence(tok)) emit();
  }
  emit();
  return out;
}

function endsSentence(tok: string): boolean {
  const t = tok.replace(/[)"'»\]*_]+$/, "");
  if (t === "") return false;
  const last = t[t.length - 1];
  if (last !== "." && last !== "!" && last !== "?") return false;
  if (last === ".") {
    const base = t.replace(/\.+$/, "").toLowerCase();
    if (ABBREVIATIONS.has(base)) return false;
    if ([...base].length === 1 && /\p{L}/u.test(base)) return false;
  }
  return true;
}

const IMPERATIVES = new Set([
  "add", "always", "ask", "avoid", "call", "check", "close", "create", "do", "don't", "ensure", "find", "fix", "get",
  "keep", "list", "load", "make", "move", "never", "open", "pass", "prefer", "put", "read", "remove", "return", "run",
  "send", "set", "show", "start", "stop", "update", "use", "write",
]);

/** Procedure when the first word is an imperative verb of the UKAR list; Description otherwise. A heuristic: it reads no grammar. */
export function kindOf(s: string): Kind {
  const first = fields(s)[0];
  if (first === undefined) return "description";
  const w = first.replace(/^[^\p{L}']+|[^\p{L}']+$/gu, "").toLowerCase();
  return IMPERATIVES.has(w) ? "procedure" : "description";
}

const PORTUGUESE_DIACRITICS = /[ãõçáéíóúâêôà]/;
const PORTUGUESE_MARKERS = new Set([
  "não", "nao", "você", "voce", "uma", "são", "está", "também", "tambem", "ainda", "deve", "devem", "precisa", "porque", "quando",
  "onde", "erro", "erros", "falha", "arquivo", "arquivos", "sessao", "sessão", "ao", "aos", "pelo", "pela", "sem", "sobre", "entre",
  "para",
]);

/** A Portuguese diacritic letter, or at least two distinct Portuguese marker words. A lint, not a language detector. */
export function isPortuguese(s: string): boolean {
  const lower = s.toLowerCase();
  if (PORTUGUESE_DIACRITICS.test(lower)) return true;
  const seen = new Set<string>();
  for (const tok of fields(lower)) {
    const t = tok.replace(/^[^\p{L}]+|[^\p{L}]+$/gu, "");
    if (PORTUGUESE_MARKERS.has(t)) seen.add(t);
  }
  return seen.size >= 2;
}
