// CD-UKAR-STE100-VERIFY: lint the most recent agent replies after the last compaction of a Claude Code session.
// Usage: node --experimental-strip-types scripts/ste-reply-sample.mts <transcript.jsonl> [--n 20]
// The report counts the replies with a sentence over the limit and the replies in another language.
// Exit code 0 when no reply is in another language and at most 1 reply is over the limit, else 1.
import { readFileSync } from "node:fs";
import { pathToFileURL } from "node:url";
import { lint } from "../ukar-mcp/src/ste/lint.ts";

export interface Reply {
  index: number;
  text: string;
}

export interface ReplyReport {
  index: number;
  words: number;
  tooLong: string[];
  otherLanguage: string[];
}

export interface Summary {
  replies: number;
  withLongSentence: number;
  inOtherLanguage: number;
  pass: boolean;
  failures: ReplyReport[];
}

const MIN_CHARS = 40;

/** The text of a line when it is an agent reply: role assistant, text blocks only. */
function replyText(line: string): string | undefined {
  let j: { message?: { role?: string; content?: unknown } };
  try {
    j = JSON.parse(line);
  } catch {
    return undefined;
  }
  const m = j.message;
  if (m?.role !== "assistant" || !Array.isArray(m.content)) return undefined;
  const text = (m.content as Array<{ type?: string; text?: string }>)
    .filter((b) => b.type === "text" && typeof b.text === "string")
    .map((b) => (b.text as string).trim())
    .join("\n\n");
  return text.length >= MIN_CHARS ? text : undefined;
}

/** True when the line is the summary that a compaction wrote. */
function isCompaction(line: string): boolean {
  return line.includes('"isCompactSummary":true');
}

/** The n most recent agent replies after the last compaction (all replies when there is none). */
export function collectReplies(lines: string[], n: number): Reply[] {
  let start = -1;
  lines.forEach((l, i) => {
    if (isCompaction(l)) start = i;
  });
  const replies: Reply[] = [];
  for (let i = start + 1; i < lines.length; i++) {
    const text = replyText(lines[i] as string);
    if (text !== undefined) replies.push({ index: i, text });
  }
  return replies.slice(-n);
}

/** Lints each reply and counts the long sentences and the replies in another language. */
export function summarize(replies: Reply[]): Summary {
  const failures: ReplyReport[] = [];
  let withLong = 0;
  let other = 0;
  for (const r of replies) {
    const rep = lint(r.text);
    const tooLong = rep.violations.filter((v) => v.reason === "too-long").map((v) => rep.sentences[v.index]?.text.slice(0, 100) ?? "");
    const otherLanguage = rep.violations.filter((v) => v.reason === "portuguese").map((v) => rep.sentences[v.index]?.text.slice(0, 100) ?? "");
    if (tooLong.length > 0) withLong++;
    if (otherLanguage.length > 0) other++;
    if (tooLong.length > 0 || otherLanguage.length > 0) {
      failures.push({ index: r.index, words: rep.sentences.reduce((a, s) => a + s.words, 0), tooLong, otherLanguage });
    }
  }
  return { replies: replies.length, withLongSentence: withLong, inOtherLanguage: other, pass: other === 0 && withLong <= 1, failures };
}

function main(): void {
  const args = process.argv.slice(2);
  const file = args.find((a) => !a.startsWith("--") && a !== args[args.indexOf("--n") + 1]);
  const nArg = args.indexOf("--n");
  const n = nArg >= 0 ? Number(args[nArg + 1]) : 20;
  if (!file || !Number.isInteger(n) || n < 1) {
    process.stderr.write("usage: node --experimental-strip-types scripts/ste-reply-sample.mts <transcript.jsonl> [--n 20]\n");
    process.exit(2);
  }
  const lines = readFileSync(file, "utf8").split("\n").filter(Boolean);
  const replies = collectReplies(lines, n);
  const s = summarize(replies);
  console.log(JSON.stringify({ file, sample: n, replies: s.replies, with_long_sentence: s.withLongSentence, in_other_language: s.inOtherLanguage, pass: s.pass }, null, 2));
  for (const f of s.failures) {
    console.log(`line ${f.index}: ${f.tooLong.length} long, ${f.otherLanguage.length} other language`);
    for (const t of [...f.tooLong, ...f.otherLanguage].slice(0, 3)) console.log(`  ${t}`);
  }
  process.exit(s.pass ? 0 : 1);
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) main();
