// Reads the little Markdown that agents use in answers. The page builds
// elements from the result, so nothing in an answer can become HTML.

// Returns blocks: {type: "code", text}, {type: "heading" | "text", parts} and
// {type: "list", ordered, start, items: [parts]}.
export function parse(source) {
  const blocks = [];
  const lines = source.replace(/\r\n?/g, "\n").split("\n");
  let paragraph = [];
  const flush = () => {
    if (paragraph.length) blocks.push({type: "text", parts: inline(paragraph.join("\n"))});
    paragraph = [];
  };
  for (let i = 0; i < lines.length; i++) {
    const line = lines[i];
    const fence = line.match(/^\s*(```+|~~~+)/);
    if (fence) {
      flush();
      const code = [];
      while (++i < lines.length && !lines[i].trim().startsWith(fence[1])) code.push(lines[i]);
      blocks.push({type: "code", text: code.join("\n")});
      continue;
    }
    const heading = line.match(/^#{1,6}\s+(\S.*)$/);
    const item = line.match(/^\s*(?:[-*+]|(\d{1,9})[.)])\s+(.*)$/);
    if (heading) {
      flush();
      blocks.push({type: "heading", parts: inline(withoutMarks(heading[1]))});
    } else if (item) {
      flush();
      const ordered = item[1] !== undefined;
      let list = blocks.at(-1);
      if (list?.type !== "list" || list.ordered !== ordered || list.ended) {
        list = {type: "list", ordered, start: ordered ? Number(item[1]) : 1, items: []};
        blocks.push(list);
      }
      list.items.push(inline(item[2]));
    } else if (/^\s*\|.*\|\s*$/.test(line)) { // tables keep their columns
      flush();
      const table = [line];
      while (/^\s*\|.*\|\s*$/.test(lines[i + 1] ?? "")) table.push(lines[++i]);
      blocks.push({type: "code", text: table.join("\n")});
    } else if (line.trim()) {
      paragraph.push(line);
    } else {
      flush();
    }
  }
  flush();
  return blocks;
}

// Takes off the # that may end a heading.
function withoutMarks(text) {
  text = text.trimEnd();
  let end = text.length;
  while (text[end - 1] === "#") end--;
  return end < text.length && /\s/.test(text[end - 1] ?? " ") ? text.slice(0, end).trimEnd() : text;
}

// The lengths are limited, because an answer full of marks without an end would
// otherwise take minutes. Returns parts: {type: "text" | "code" | "strong" | "em", text}.
function inline(text) {
  const parts = [];
  let last = 0;
  const add = (type, t) => { if (t) parts.push({type, text: t}); };
  for (const m of text.matchAll(/(?<!`)(`{1,9})(?!`)(.{1,500}?)(?<!`)\1(?!`)|\*\*(\S(?:.{0,500}?\S)?)\*\*|(?<![\w*])\*([^\s*](?:[^*]{0,500}[^\s*])?)\*(?![\w*])|\[([^\[\]\n]{1,500})\]\(([^)\s]{1,2000})\)/gs)) {
    add("text", text.slice(last, m.index));
    if (m[2] !== undefined) add("code", m[2].trim() || m[2]);
    else if (m[3] !== undefined) add("strong", m[3]);
    else if (m[4] !== undefined) add("em", m[4]);
    else add("text", m[5] === m[6] ? m[5] : `${m[5]} (${m[6]})`); // where it leads is always visible
    last = m.index + m[0].length;
  }
  add("text", text.slice(last));
  return parts;
}

// Returns elements for an answer.
export function render(source, doc = document) {
  const make = (tag, children) => { const e = doc.createElement(tag); e.append(...children); return e; };
  const line = (parts) => parts.map((p) => p.type === "text" ? p.text : make(p.type === "code" ? "code" : p.type, [p.text]));
  return parse(source).map((b) => {
    if (b.type === "code") return make("pre", [b.text]);
    if (b.type === "heading") return make("p", [make("strong", line(b.parts))]);
    if (b.type === "text") return make("p", line(b.parts));
    const list = make(b.ordered ? "ol" : "ul", b.items.map((i) => make("li", line(i))));
    if (b.ordered) list.start = b.start;
    return list;
  });
}
