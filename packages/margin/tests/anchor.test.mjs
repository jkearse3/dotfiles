// src/margin/anchor.js finding commented passages in changed text, run with
// `node --test`. The page loads anchor.js as a plain script, so the test runs
// it in a fresh context and reads its functions from there.

import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";
import vm from "node:vm";

const anchor = vm.createContext({});
vm.runInContext(
  readFileSync(new URL("../src/margin/anchor.js", import.meta.url), "utf8"),
  anchor,
);
const { locateQuote, quoteWithContext } = anchor;

// The 1-based line of TEXT at OFFSET, standing in for the page's source lines.
function lineIn(text) {
  return (offset) => text.slice(0, offset).split("\n").length;
}

// The passage a reader commenting on the first QUOTE after AFTER in TEXT
// stores, as the page builds it.
function commentOn(text, quote, after = 0) {
  const start = text.indexOf(quote, after);
  assert.notEqual(start, -1, `${quote} is not in the text`);
  return {
    ...quoteWithContext(text, start, start + quote.length),
    line_hint: lineIn(text)(start),
  };
}

// Where locateQuote finds PASSAGE in TEXT, copied out of the script's context
// so deepEqual compares it as a plain object of this one.
function locate(text, passage) {
  const location = locateQuote(text, passage, lineIn(text));
  return location === null ? null : { ...location };
}

// Where QUOTE starts at or after FROM in TEXT, as locate reports it.
function span(text, quote, from = 0) {
  const start = text.indexOf(quote, from);
  return { start, end: start + quote.length };
}

test("finds a passage after a paragraph is inserted before it", () => {
  const original =
    "Intro.\nKeys rotate every night at two.\nThe end of the plan.\n";
  const passage = commentOn(original, "every night");
  const revised =
    "Intro.\nA new paragraph about something else.\n" +
    "Keys rotate every night at two.\nThe end of the plan.\n";

  assert.deepEqual(locate(revised, passage), span(revised, "every night"));
});

test("reports a passage edited away as not found", () => {
  const original = "Intro.\nKeys rotate every night at two.\nThe end.\n";
  const passage = commentOn(original, "every night");
  const revised = "Intro.\nKeys rotate weekly at two.\nThe end.\n";

  assert.equal(locate(revised, passage), null);
});

test("tells identical quotes apart by their context", () => {
  const text =
    "# Tokens\n\nWe rotate the token daily.\n\n" +
    "The service checks each request.\nThen it must rotate the token daily.\n";
  const later = commentOn(text, "rotate the token daily", text.indexOf("must"));
  // A line hint nearer the first occurrence loses to the matching context.
  const passage = { ...later, line_hint: 3 };

  assert.deepEqual(
    locate(text, passage),
    span(text, "rotate the token daily", text.indexOf("must")),
  );
});

test("prefers the occurrence nearest the line hint when context ties", () => {
  const text = "x\nsame words here\ny\nz\nsame words here\n";
  const passage = {
    quote: "same words",
    prefix: "",
    suffix: " here\n",
    line_hint: 5,
  };

  assert.deepEqual(
    locate(text, passage),
    span(text, "same words", text.lastIndexOf("same")),
  );
});

test("does not move a rewritten passage to unrelated identical text", () => {
  const original =
    "Deploys run nightly. Then the token expires after an hour.\n";
  const passage = commentOn(original, "the token");
  const revised =
    "Deploys run nightly. Tokens last one hour.\n" +
    "Elsewhere: renew the token when asked.\n";

  assert.equal(locate(revised, passage), null);
});

test("asks for no more context than was stored", () => {
  // A quote at the very start of a short document stores four characters of
  // context, below the usual minimum, so matching all four is enough.
  const passage = { quote: "Title", prefix: "", suffix: " one", line_hint: 1 };

  assert.deepEqual(locate("Title one\n", passage), span("Title one", "Title"));
  assert.equal(locate("Title two\n", passage), null);
});
