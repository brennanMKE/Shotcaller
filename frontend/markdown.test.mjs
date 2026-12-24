import test from "node:test";
import assert from "node:assert/strict";
import {parse} from "./markdown.mjs";

const flat = (parts) => parts.map((p) => p.type === "text" ? p.text : `${p.type}<${p.text}>`).join("");
const read = (s) => parse(s).map((b) => b.type === "code" ? `code:${b.text}` : b.type === "list" ? `${b.ordered ? `ol${b.start}` : "ul"}:${b.items.map(flat).join("|")}` : `${b.type}:${flat(b.parts)}`);

test("answers", () => {
  assert.deepEqual(read("## Done\nI ran `go test` and **all** passed.\nNext line\n\n- one\n- *two*\n\n3. three\n4. four\n\n```go\nx := \"**no**\"\n\ny\n```\nend"),
    ["heading:Done", "text:I ran code<go test> and strong<all> passed.\nNext line", "ul:one|em<two>", "ol3:three|four", "code:x := \"**no**\"\n\ny", "text:end"]);
  assert.deepEqual(read("| a | b |\n|---|---|\n| 1 | 2 |"), ["code:| a | b |\n|---|---|\n| 1 | 2 |"]);
  assert.deepEqual(read("[the site](https://a.example/x) 2 * 3 * 4 snake_case **"), ["text:the site (https://a.example/x) 2 * 3 * 4 snake_case **"]);
});
test("odd input stays text", () => {
  assert.deepEqual(read("<img src=x onerror=alert(1)>"), ["text:<img src=x onerror=alert(1)>"]);
  assert.deepEqual(read("```\nnever closed"), ["code:never closed"]);
  assert.deepEqual(read(""), []);
  assert.ok(parse("*".repeat(5000) + "a" + "`".repeat(5000)).length); // and quickly
});

test("marks without an end don't take long", () => {
  const start = performance.now();
  for (const mark of ["[", "**a ", "*a ", "`", "` ``", "[a](", "# ", "#", " #"]) parse(mark.repeat(128_000 / mark.length));
  parse(`# a${" ".repeat(128_000)}b`);
  assert.ok(performance.now() - start < 3000, `${performance.now() - start} ms`);
});

test("only the marks that end a heading go", () => {
  assert.deepEqual(["# One ##", "## C#", "# Two"].map((h) => parse(h)[0].parts[0].text), ["One", "C#", "Two"]);
});
