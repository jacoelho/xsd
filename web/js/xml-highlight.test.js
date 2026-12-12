import assert from "node:assert/strict";
import test from "node:test";
import { Worker } from "node:worker_threads";

import { highlightXML } from "./xml-highlight.js";

const span = (tokenClass, escaped) => `<span class="${tokenClass}">${escaped}</span>`;
const punc = (escaped) => span("tok-punc", escaped);
const tag = (escaped) => span("tok-tag", escaped);
const attr = (escaped) => span("tok-attr", escaped);
const string = (escaped) => span("tok-string", escaped);

const markupCases = [
  { name: "empty text", text: "", want: "" },
  { name: "character data", text: "a & b > c", want: "a &amp; b &gt; c" },
  { name: "comment", text: "<!-- a < b -->", want: span("tok-comment", "&lt;!-- a &lt; b --&gt;") },
  { name: "empty comment", text: "<!---->", want: span("tok-comment", "&lt;!----&gt;") },
  { name: "CDATA section", text: "<![CDATA[x > y & z]]>", want: span("tok-decl", "&lt;![CDATA[x &gt; y &amp; z]]&gt;") },
  { name: "processing instruction", text: '<?xml version="1.0"?>', want: punc('&lt;?xml version="1.0"?&gt;') },
  {
    name: "start tag with two attributes",
    text: `<a b="1" c='2'>`,
    want: punc("&lt;") + tag("a") + " " + attr("b") + punc("=") + string('"1"') +
      " " + attr("c") + punc("=") + string("'2'") + punc("&gt;"),
  },
  {
    name: "attribute with space around the equals sign",
    text: '<a b = "1">',
    want: punc("&lt;") + tag("a") + " " + attr("b") + punc(" = ") + string('"1"') + punc("&gt;"),
  },
  {
    name: "attribute value with markup characters",
    text: '<a b="x&amp;y">',
    want: punc("&lt;") + tag("a") + " " + attr("b") + punc("=") + string('"x&amp;amp;y"') + punc("&gt;"),
  },
  {
    name: "attribute without a quoted value",
    text: "<a b c=1>",
    want: punc("&lt;") + tag("a") + " b c" + punc("=") + "1" + punc("&gt;"),
  },
  {
    name: "attribute whose quote never closes",
    text: '<a b="1 c>',
    want: punc("&lt;") + tag("a") + " b" + punc("=") + '"1 c' + punc("&gt;"),
  },
  { name: "end tag", text: "</a>", want: punc("&lt;/") + tag("a") + punc("&gt;") },
  { name: "empty-element tag", text: "<a/>", want: punc("&lt;") + tag("a") + punc("/&gt;") },
  {
    name: "empty-element tag with an attribute",
    text: '<a b="1" />',
    want: punc("&lt;") + tag("a") + " " + attr("b") + punc("=") + string('"1"') + " " + punc("/&gt;"),
  },
  { name: "declaration", text: "<!DOCTYPE a>", want: punc("&lt;") + tag("!DOCTYPE") + " a" + punc("&gt;") },
  { name: "tag without a name", text: "</>", want: punc("&lt;/&gt;") },
  {
    name: "element with content",
    text: "<a>1 &lt; 2</a>",
    want: punc("&lt;") + tag("a") + punc("&gt;") + "1 &amp;lt; 2" + punc("&lt;/") + tag("a") + punc("&gt;"),
  },
  { name: "unterminated tag", text: '<a b="1"', want: '&lt;a b="1"' },
  { name: "unterminated comment", text: "<!-- a > b", want: "&lt;!-- a &gt; b" },
  { name: "unterminated CDATA section", text: "<![CDATA[ a > b", want: "&lt;![CDATA[ a &gt; b" },
  { name: "unterminated processing instruction", text: "<?a b>", want: "&lt;?a b&gt;" },
  {
    name: "tag after an unterminated comment",
    text: "<!-- a <b/>",
    want: "&lt;!-- a " + punc("&lt;") + tag("b") + punc("/&gt;"),
  },
  {
    name: "tag after a tag that never closes",
    text: "<a <b>",
    want: "&lt;a " + punc("&lt;") + tag("b") + punc("&gt;"),
  },
];

for (const { name, text, want } of markupCases) {
  test(`marks up ${name}`, () => {
    assert.equal(highlightXML(text), want);
  });
}

test("the 20,000 span limit covers a whole document and resets for each edit", () => {
  const text = "<a/>".repeat(6_666) + "<!----><?a?>";
  assert.equal(highlightXML(text + "<!---->"), null);
  assert.equal(highlightXML(text), (punc("&lt;") + tag("a") + punc("/&gt;")).repeat(6_666) +
    span("tok-comment", "&lt;!----&gt;") + punc("&lt;?a?&gt;"));
});

test("one tag can exhaust the span limit on attributes or bare punctuation", () => {
  assert.equal(highlightXML('<a' + ' b="c"'.repeat(7_000) + '>'), null);
  assert.equal(highlightXML("<a " + "=".repeat(20_000) + ">"), null);
});

const admittedBytes = 2 * 1024 * 1024;
const linearBudgetMs = 10_000;

function repeatToLength(unit, length) {
  return unit.repeat(Math.ceil(length / unit.length)).slice(0, length);
}

const linearCases = [
  {
    name: "comment openers that never close",
    text: repeatToLength("<!--", admittedBytes),
    want: repeatToLength("&lt;!--", admittedBytes / 4 * 7),
  },
  {
    name: "a tag holding one long name without a value",
    text: "<a " + "b".repeat(admittedBytes - 4) + ">",
    want: punc("&lt;") + tag("a") + " " + "b".repeat(admittedBytes - 4) + punc("&gt;"),
  },
  {
    name: "a declaration holding one long literal",
    text: '<!DOCTYPE a [<!ENTITY e "' + "v".repeat(admittedBytes - 33) + '">]><a/>',
    want: "&lt;!DOCTYPE a [" + punc("&lt;") + tag("!ENTITY") + ' e "' + "v".repeat(admittedBytes - 33) + '"' +
      punc("&gt;") + "]&gt;" + punc("&lt;") + tag("a") + punc("/&gt;"),
  },
  {
    name: "tag openers that never close",
    text: "<".repeat(admittedBytes - 1) + ">",
    want: "&lt;".repeat(admittedBytes - 1) + "&gt;",
  },
];

for (const { name, text, want } of linearCases) {
  test(`highlights ${name} at the admitted size in linear time`, async () => {
    assert.equal(text.length, admittedBytes);
    const markup = await highlightInWorker(text, linearBudgetMs);
    assert.ok(markup === want, "markup differs from the expected markup");
  });
}

// A synchronous call would hold the test runner for as long as the scan takes,
// so the scan runs in a worker the test can terminate.
function highlightInWorker(text, budgetMs) {
  return new Promise((resolve, reject) => {
    const worker = new Worker(
      `const { parentPort, workerData } = require("node:worker_threads");
      import(workerData.module).then(({ highlightXML }) => {
        parentPort.postMessage(highlightXML(workerData.text));
      });`,
      { eval: true, workerData: { module: new URL("./xml-highlight.js", import.meta.url).href, text } },
    );
    const timer = setTimeout(() => {
      void worker.terminate();
      reject(new assert.AssertionError({ message: `highlighting took longer than ${budgetMs} ms` }));
    }, budgetMs);
    worker.once("message", (markup) => {
      clearTimeout(timer);
      void worker.terminate();
      resolve(markup);
    });
    worker.once("error", (err) => {
      clearTimeout(timer);
      reject(err);
    });
  });
}
