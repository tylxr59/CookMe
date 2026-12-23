// Tests for the browser helpers that don't need a DOM.
// Run with: node --test tests/web.test.js
import { test } from "node:test";
import assert from "node:assert/strict";
import {
  escapeHtml, formatTime, groupsToText, imageMarkup, imageSrc, inline, prose, recipeUrl, tagGroups, textToGroups
} from "../web/static/util.js";

test("escapeHtml escapes markup", () => {
  assert.equal(escapeHtml(`<a href="x">'&'</a>`), "&lt;a href=&quot;x&quot;&gt;&#039;&amp;&#039;&lt;/a&gt;");
  assert.equal(escapeHtml(null), "");
});

test("inline renders bold, italics, and safe links only", () => {
  assert.equal(inline("**Hot** pan, *gently*"), "<strong>Hot</strong> pan, <em>gently</em>");
  assert.equal(inline("[site](https://example.com)"), '<a href="https://example.com" target="_blank" rel="noreferrer">site</a>');
  assert.equal(inline("[x](javascript:alert(1))"), "[x](javascript:alert(1))");
  assert.equal(inline("<img src=x onerror=alert(1)>"), "&lt;img src=x onerror=alert(1)&gt;");
  assert.equal(inline("2 * 3 * 4"), "2 * 3 * 4");
});

test("prose makes paragraphs and lists", () => {
  assert.equal(prose("One\ntwo\n\n- a\n- b"), "<p>One<br>two</p><ul><li>a</li><li>b</li></ul>");
  assert.equal(prose(""), "");
});

test("imageMarkup offers smaller copies of local photos only", () => {
  const card = imageMarkup({ image: "images/a, b.jpg" }, "lazy", "240px");
  assert.match(card, /srcset="images\/a%2C%20b\.jpg\?w=400 400w, images\/a%2C%20b\.jpg\?w=600 600w, images\/a%2C%20b\.jpg\?w=800 800w" sizes="240px"/);
  assert.match(card, /src="images\/a%2C%20b\.jpg"/);
  assert.doesNotMatch(imageMarkup({ image: "images/a.jpg" }, "eager"), /srcset/);
  assert.doesNotMatch(imageMarkup({ image: "https://example.com/x.jpg" }, "lazy", "240px"), /srcset/);
});

test("tagGroups counts recipes per tag and splits only a long list", () => {
  const short = [{ tags: ["Pasta", "dinner"] }, { tags: ["pasta", "PASTA"] }, { tags: [] }];
  assert.deepEqual(tagGroups(short), { popular: [], more: [["dinner", 1], ["Pasta", 2]] });
  const long = [
    { tags: ["beef", "dinner", ...Array.from({ length: 12 }, (_, i) => `t${String(i).padStart(2, "0")}`)] },
    ...Array.from({ length: 3 }, () => ({ tags: ["dinner", "beef"] })), { tags: ["dinner"] }
  ];
  const { popular, more } = tagGroups(long);
  assert.deepEqual(popular, [["dinner", 5], ["beef", 4]]);
  assert.equal(more.length, 12);
  assert.deepEqual(tagGroups([]), { popular: [], more: [] });
});

test("imageSrc points at the images folder or a web address", () => {
  assert.equal(imageSrc("images/a b.jpg"), "images/a%20b.jpg");
  assert.equal(imageSrc("https://example.com/x.jpg"), "https://example.com/x.jpg");
  assert.equal(imageSrc("images/../cookme.db"), "images/..%2Fcookme.db");
  assert.equal(imageSrc(""), "");
});

test("recipeUrl keeps old ?recipe= links working", () => {
  assert.equal(recipeUrl({ slug: "tyler-s-focaccia" }), "?recipe=tyler-s-focaccia");
});

test("formatTime", () => {
  assert.equal(formatTime(0), "–");
  assert.equal(formatTime(45), "45m");
  assert.equal(formatTime(60), "1h");
  assert.equal(formatTime(525), "8h 45m");
});

test("editor text round-trips through groups", () => {
  const groups = [
    { heading: "", items: ["2 cups flour", "1 tsp salt"] },
    { heading: "Sauce", items: ["1 cup cream"] }
  ];
  const text = groupsToText(groups);
  assert.equal(text, "2 cups flour\n1 tsp salt\n# Sauce\n1 cup cream");
  assert.deepEqual(textToGroups(text), groups);
  assert.deepEqual(textToGroups("1. Mix\n\n2) Bake\n- Serve\n• Eat"), [{ heading: "", items: ["Mix", "Bake", "Serve", "Eat"] }]);
  assert.equal(groupsToText([{ heading: "", items: ["Line one\nline two"] }]), "Line one line two");
});

test("appearance follows the device until a local choice and keeps the shared palette", async () => {
  const { readFile } = await import("node:fs/promises");
  const { runInNewContext } = await import("node:vm");
  const script = await readFile(new URL("../web/static/theme.js", import.meta.url), "utf8");
  const prefs = new Map();
  const storage = {
    getItem: key => prefs.get(key),
    setItem: (key, value) => prefs.set(key, value),
    removeItem: key => prefs.delete(key)
  };

  function load() {
    const dataset = { defaultTheme: "basil" };
    const media = new EventTarget();
    const follow = new EventTarget();
    const document = new EventTarget();
    const buttons = ["light", "dark", "hollow"].map(mode => Object.assign(new EventTarget(), {
      dataset: { mode },
      setAttribute(name, value) { this[name] = value; }
    }));
    Object.assign(document, {
      documentElement: { dataset },
      querySelectorAll: () => buttons,
      getElementById: () => follow,
      querySelector: () => null
    });
    runInNewContext(script, { document, window: { matchMedia: () => media }, localStorage: storage });
    document.dispatchEvent(new Event("DOMContentLoaded"));
    return { dataset, media, follow, buttons };
  }

  const { dataset, media, buttons } = load();
  assert.equal(dataset.scheme, "light");
  media.matches = true;
  media.dispatchEvent(new Event("change"));
  assert.equal(dataset.scheme, "dark");
  buttons[2].dispatchEvent(new Event("click"));
  assert.equal(dataset.palette, "hollow");
  assert.equal(buttons[2]["aria-pressed"], "true");
  const next = load();
  assert.equal(next.dataset.palette, "hollow");
  assert.equal(next.dataset.scheme, "dark");
  next.buttons[1].dispatchEvent(new Event("click"));
  assert.equal(next.dataset.palette, "basil");
  assert.equal(next.dataset.scheme, "dark");
  next.follow.dispatchEvent(new Event("change"));
  assert.equal(next.dataset.scheme, "dark");
  next.follow.checked = true;
  next.follow.dispatchEvent(new Event("change"));
  assert.equal(next.dataset.scheme, "light");
  assert.equal(prefs.size, 0);
});
