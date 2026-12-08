// Run by TestMarkdownRenderer (md_test.go): node --test e2e/md_test.mjs
import { test } from "node:test";
import assert from "node:assert/strict";
import { parse, inline } from "../web/md.js";

test("bold, italic and code become spans, not literal symbols", () => {
  assert.deepEqual(inline("a **b** and *c* with `d`"), [
    { t: "text", v: "a " }, { t: "b", v: "b" }, { t: "text", v: " and " },
    { t: "i", v: "c" }, { t: "text", v: " with " }, { t: "code", v: "d" },
  ]);
});

test("snake_case and lone asterisks stay text", () => {
  assert.deepEqual(inline("use file_name_here and 2 * 3 * 4"), [{ t: "text", v: "use file_name_here and 2 * 3 * 4" }]);
});

test("markup in model text stays text", () => {
  const html = "<img src=x onerror=alert(1)> **<b>hi</b>**";
  const spans = inline(html);
  assert.equal(spans.map((s) => s.v).join(""), "<img src=x onerror=alert(1)> <b>hi</b>");
  assert.ok(spans.every((s) => ["text", "b", "i", "code"].includes(s.t)));
});

test("links are shown as text with their address, never as links", () => {

  assert.ok(inline("see [the form](https://x.org/a)").every((s) => s.t === "text"));
  assert.equal(inline("see [the form](https://x.org/a)")[0].v, "see the form (https://x.org/a)");
});

test("blocks: heading, bullets, numbers, paragraph, code fence", () => {
  const b = parse("## Steps\n\n1. Call\n2. Ask\n\n- one\n- **two**\n\nPlain line\nnext line\n\n```\nx < y\n```");
  assert.deepEqual(b.map((x) => x.k), ["h", "ol", "ul", "p", "pre"]);
  assert.equal(b[1].items.length, 2);
  assert.deepEqual(b[2].items[1], [{ t: "b", v: "two" }]);
  assert.deepEqual(b[3].spans, [{ t: "text", v: "Plain line\nnext line" }]);
  assert.equal(b[4].code, "x < y");
});
