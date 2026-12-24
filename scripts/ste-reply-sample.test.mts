// Run: node --experimental-strip-types --test scripts/ste-reply-sample.test.mts
import assert from "node:assert/strict";
import { test } from "node:test";
import { collectReplies, summarize } from "./ste-reply-sample.mts";

const reply = (text: string): string => JSON.stringify({ message: { role: "assistant", content: [{ type: "text", text }] } });
const user = (text: string): string => JSON.stringify({ message: { role: "user", content: text } });
const compaction = (): string => JSON.stringify({ isCompactSummary: true, message: { role: "user", content: "This session is being continued" } });
const tool = (): string => JSON.stringify({ message: { role: "assistant", content: [{ type: "tool_use", name: "x" }] } });

const GOOD = "The core runs the new build. All tests pass.";
const LONG = "The proxy reads the header of the health answer and then it selects the lean profile before the first tool call of the process starts, even when the user did not set it.";
const PORTUGUESE = "Os testes passaram e o serviço está no ar agora.";

test("collects only the replies after the last compaction, and skips tool lines and short text", () => {
  const lines = [reply("An old reply before the first compaction that is long enough."), compaction(), reply("A reply between two compactions that is long enough."), compaction(), user("hello"), tool(), reply("ok"), reply(GOOD)];
  const got = collectReplies(lines, 20);
  assert.equal(got.length, 1);
  assert.equal(got[0]?.text, GOOD);
});

test("keeps the n most recent replies", () => {
  const lines = [compaction(), ...Array.from({ length: 30 }, (_, i) => reply(`Reply number ${i} that is long enough to count here.`))];
  const got = collectReplies(lines, 20);
  assert.equal(got.length, 20);
  assert.match(got[19]?.text ?? "", /number 29/);
  assert.match(got[0]?.text ?? "", /number 10/);
});

test("all replies count when the transcript has no compaction", () => {
  assert.equal(collectReplies([reply(GOOD), reply(GOOD)], 20).length, 2);
});

test("the summary counts a long sentence and another language, and passes within the limit", () => {
  const ok = summarize(collectReplies([compaction(), reply(GOOD), reply(GOOD)], 20));
  assert.deepEqual([ok.replies, ok.withLongSentence, ok.inOtherLanguage, ok.pass], [2, 0, 0, true]);

  const oneLong = summarize(collectReplies([compaction(), reply(GOOD), reply(LONG)], 20));
  assert.deepEqual([oneLong.withLongSentence, oneLong.pass], [1, true], "at most 1 long reply is allowed");

  const twoLong = summarize(collectReplies([compaction(), reply(LONG), reply(LONG)], 20));
  assert.deepEqual([twoLong.withLongSentence, twoLong.pass], [2, false]);

  const pt = summarize(collectReplies([compaction(), reply(GOOD), reply(PORTUGUESE)], 20));
  assert.deepEqual([pt.inOtherLanguage, pt.pass], [1, false], "one reply in another language fails");
  assert.equal(pt.failures.length, 1);
});
