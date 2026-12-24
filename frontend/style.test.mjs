// The colors of every theme can be read by people with weak sight: WCAG 2.1,
// level AA, and level AAA for the theme that promises contrast.
import assert from "node:assert/strict";
import {readFileSync} from "node:fs";
import test from "node:test";

const read = (file) => readFileSync(new URL(file, import.meta.url), "utf8");
const css = read("style.css");
const end = css.indexOf("/* Below here");
const themes = Object.fromEntries([...css.slice(0, end).matchAll(/\[data-theme="(\w+)"\] \{([^}]*)\}/g)].map(([, theme, block]) =>
  [theme, Object.fromEntries([...block.matchAll(/--([\w-]+):\s*(?:light-dark\((#\w{6}), (#\w{6})\)|(#\w{6}));/g)].map(([, name, light, dark, both]) => [name, [light ?? both, dark ?? both]]))]));
const names = Object.keys(themes);

const luminance = (hex) => [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16) / 255)
  .map((v) => v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4)
  .reduce((sum, v, i) => sum + v * [0.2126, 0.7152, 0.0722][i], 0);
const contrast = (a, b) => {
  const [high, low] = [luminance(a), luminance(b)].sort((x, y) => y - x);
  return (high + 0.05) / (low + 0.05);
};

const texts = ["ink bg", "ink surface", "ink you", "muted bg", "muted surface", "muted you", "on-primary primary", "on-accent accent", "bad bg", "bad surface", "good bg", "good surface"];
const shapes = ["edge bg", "edge surface", "primary bg", "primary surface", "mark-ink mark", "mark-soft mark", "mark-live mark"];
const limits = {contrast: [7, 4.5]}; // text, then borders and glyphs

for (const [theme, tokens] of Object.entries(themes)) {
  test(`contrast of ${theme}`, () => {
    const [text, shape] = limits[theme] ?? [4.5, 3];
    for (const [limit, pairs] of [[text, texts], [shape, shapes]]) {
      for (const pair of pairs) {
        const [a, b] = pair.split(" ").map((name) => tokens[name]);
        for (const i of [0, 1]) {
          const got = contrast(a[i], b[i]);
          assert.ok(got >= limit, `${pair}, ${["light", "dark"][i]}: ${got.toFixed(2)} is below ${limit}`);
        }
      }
    }
  });
}

test("every theme has every color", () => {
  assert.ok(names.length > 1);
  for (const theme of names) assert.deepEqual(Object.keys(themes[theme]), Object.keys(themes[names[0]]), theme);
});

test("colors only come from the tokens", () => {
  assert.ok(end > 0);
  const rest = css.slice(end);
  assert.deepEqual(rest.match(/#[0-9a-f]{3,8}\b(?=[;,) ])|\brgba?\(/gi) ?? [], []);
});

test("Settings, the settings file and the colors know the same themes", () => {
  const go = read("../internal/config/config.go");
  assert.deepEqual(go.match(/Themes = \[\]string\{([^}]*)\}/)[1].split(", ").map((name) => JSON.parse(name)), names);
  assert.deepEqual([...read("index.html").matchAll(/name="theme" value="(\w+)"/g)].map(([, name]) => name), names);
  assert.match(css, new RegExp(`^:root, \\[data-theme="${names[0]}"\\] \\{`, "m")); // the first is what a page without a choice gets
  for (const [, name, label] of read("index.html").matchAll(/data-theme="(\w+)"[^\n]*<\/span> ([^<]+)<\/label>/g)) assert.ok(label.trim(), `${name} has a name in words`);
});
