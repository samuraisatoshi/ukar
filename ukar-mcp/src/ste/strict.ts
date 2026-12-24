// The strict mode of the ASD-STE100 lint (card CD-GROOMING-DET-STE-CHECK). It checks the rules of lint() and three more:
// a paragraph of more than PARAGRAPH_LIMIT sentences, a contraction, and the forms etc, e.g., i.e. and and/or.
// lint() does not check the new rules, so its old callers give the same answers as before.
// The Go twin is internal/domain/ste/strict.go. Both pass internal/domain/ste/testdata/strict_vectors.json.
// Pure: no I/O and no dependency.

import { countWords, isPortuguese, kindOf, limitOf, parseText, type Reason, type Sentence } from "./lint.js";

export const PARAGRAPH_LIMIT = 6;

export type StrictReason = Reason | "paragraph-too-long" | "contraction" | "forbidden-form";

export interface StrictViolation {
  index: number;
  reason: StrictReason;
}

/** A note is advice: it never blocks. */
export interface Note {
  index: number;
  reason: "passive";
}

export interface StrictReport {
  sentences: Sentence[];
  violations: StrictViolation[];
  notes: Note[];
  ok: boolean;
}

const CODE_SPAN = /`[^`]*`/g;

/** A negative (n't), a form of be, have, will or would (re, ve, ll, d, m), or is (s) after a pronoun or a question word. A possessive is not a contraction. */
const CONTRACTION = /\b[a-z]+n['’]t\b|\b[a-z]+['’](?:re|ve|ll|d|m)\b|\b(?:it|that|there|here|what|where|who|he|she|let|how|when|why)['’]s\b/i;

const TRIM = /^[.,;:!?()[\]{}"'*_]+|[.,;:!?()[\]{}"'*_]+$/g;

/** Splits a sentence into lower case tokens with no punctuation at the ends. */
function words(s: string): string[] {
  return s
    .toLowerCase()
    .split(/\s+/)
    .filter((t) => t !== "")
    .map((t) => t.replace(TRIM, ""));
}

function hasForbiddenForm(s: string): boolean {
  return words(s).some((t) => t === "etc" || t === "e.g" || t === "i.e" || t.includes("and/or"));
}

const BE_FORMS = new Set(["is", "are", "was", "were", "be", "been", "being"]);
const PASSIVE_ADVERBS = new Set(["not", "never", "also", "always", "only", "still", "already", "then", "now", "first", "later"]);
const IRREGULAR_PARTICIPLES = new Set([
  "made", "done", "shown", "given", "taken", "known", "written", "seen", "found", "built", "sent", "kept", "held", "put", "left",
  "chosen", "begun", "broken", "driven",
]);
/** Words that end in ed and are not a past participle. */
const NOT_PARTICIPLES = new Set(["need", "seed", "feed", "speed", "shed", "breed", "indeed"]);

function isParticiple(w: string): boolean {
  if (IRREGULAR_PARTICIPLES.has(w)) return true;
  return [...w].length > 3 && w.endsWith("ed") && !NOT_PARTICIPLES.has(w);
}

/** A heuristic, not a grammar: a form of be, then one optional adverb, then a past participle. */
function isPassive(s: string): boolean {
  const toks = words(s);
  return toks.some((t, i) => {
    if (!BE_FORMS.has(t)) return false;
    let j = i + 1;
    if (j < toks.length && PASSIVE_ADVERBS.has(toks[j])) j++;
    return j < toks.length && isParticiple(toks[j]);
  });
}

/**
 * Checks each sentence of the text. A limit over 0 is the word limit of every sentence. A limit of 0 gives each sentence
 * the limit of its kind. For one sentence the reasons come in a fixed order: too-long, portuguese, paragraph-too-long,
 * contraction, forbidden-form. A paragraph is reported once, at its first sentence. The passive voice heuristic adds a
 * note. The approved word list of ASD-STE100 is not checked.
 */
export function lintStrict(text: string, limit = 0): StrictReport {
  const { sentences: texts, paragraphs } = parseText(text);
  const countAt = new Map<number, number>(paragraphs.map((p) => [p.start, p.count]));
  const sentences: Sentence[] = [];
  const violations: StrictViolation[] = [];
  const notes: Note[] = [];
  texts.forEach((s, index) => {
    const sen: Sentence = { text: s, words: countWords(s), kind: kindOf(s) };
    sentences.push(sen);
    const maxWords = limit > 0 ? limit : limitOf(sen.kind);
    const add = (reason: StrictReason): void => {
      violations.push({ index, reason });
    };
    if (sen.words > maxWords) add("too-long");
    if (isPortuguese(s)) add("portuguese");
    if ((countAt.get(index) ?? 0) > PARAGRAPH_LIMIT) add("paragraph-too-long");
    const prose = s.replace(CODE_SPAN, " ");
    if (CONTRACTION.test(prose)) add("contraction");
    if (hasForbiddenForm(prose)) add("forbidden-form");
    if (isPassive(prose)) notes.push({ index, reason: "passive" });
  });
  return { sentences, violations, notes, ok: violations.length === 0 };
}
