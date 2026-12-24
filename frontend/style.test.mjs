// The colors can be read by people with weak sight: WCAG 2.1, level AA.
import assert from "node:assert/strict";
import {readFileSync} from "node:fs";
import test from "node:test";

const css = readFileSync(new URL("style.css", import.meta.url), "utf8");
const tokens = Object.fromEntries([...css.matchAll(/--([\w-]+):\s*(?:light-dark\((#\w{6}), (#\w{6})\)|(#\w{6}));/g)].map(([, name, light, dark, both]) => [name, [light ?? both, dark ?? both]]));

const luminance = (hex) => [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16) / 255)
  .map((v) => v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4)
  .reduce((sum, v, i) => sum + v * [0.2126, 0.7152, 0.0722][i], 0);
const contrast = (a, b) => {
  const [high, low] = [luminance(a), luminance(b)].sort((x, y) => y - x);
  return (high + 0.05) / (low + 0.05);
};

test("contrast", () => {
  const texts = ["ink bg", "ink surface", "ink you", "muted bg", "muted surface", "muted you", "on-primary primary", "on-accent accent", "bad bg", "bad surface", "good bg", "good surface"];
  const shapes = ["edge bg", "edge surface", "mark-ink mark", "mark-soft mark", "mark-live mark"];
  for (const [limit, pairs] of [[4.5, texts], [3, shapes]]) {
    for (const pair of pairs) {
      const [a, b] = pair.split(" ").map((name) => tokens[name]);
      for (const i of [0, 1]) {
        const got = contrast(a[i], b[i]);
        assert.ok(got >= limit, `${pair}, ${["light", "dark"][i]}: ${got.toFixed(2)} is below ${limit}`);
      }
    }
  }
});

test("colors only come from the tokens", () => {
  const rest = css.slice(css.indexOf("}") + 1).replace(/url\("[^"]*"\)/g, "");
  assert.deepEqual(rest.match(/#[0-9a-f]{3,8}\b(?=[;,) ])/gi) ?? [], []);
});
