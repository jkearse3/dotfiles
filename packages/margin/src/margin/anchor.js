// Finding a commented passage again after its document changed. The page
// (page.js) uses these on the text of its rendered document; nothing here
// touches the DOM, so tests/anchor.test.mjs runs it under Node. prompt.py's
// _quote_line applies locateQuote's rule to the Markdown source; change both
// together.

// Characters kept on each side of a quote to tell repeated passages apart.
const CONTEXT_LENGTH = 32;
// Characters of stored context an occurrence must still match to count as the
// commented passage, unless less context was stored. A rewritten passage then
// goes stale instead of moving to unrelated identical text.
const MIN_MATCHED_CONTEXT = 8;

// The quote TEXT[START, END) and the context stored with it to find it again.
function quoteWithContext(text, start, end) {
  return {
    quote: text.slice(start, end),
    prefix: text.slice(Math.max(0, start - CONTEXT_LENGTH), start),
    suffix: text.slice(end, end + CONTEXT_LENGTH),
  };
}

// Where PASSAGE's quote is in TEXT, as { start, end }, or null when no
// occurrence keeps enough of its context. PASSAGE carries quote, prefix,
// suffix, and line_hint (a source line or null); LINE_AT(offset) is the source
// line of TEXT at OFFSET, or null. Among the occurrences that count, the one
// matching more context wins, then the one nearest line_hint.
function locateQuote(text, passage, lineAt) {
  const { quote, prefix, suffix } = passage;
  if (quote === "") {
    return null;
  }
  const minContext = Math.min(
    MIN_MATCHED_CONTEXT,
    prefix.length + suffix.length,
  );
  let best = null;
  for (
    let start = text.indexOf(quote);
    start !== -1;
    start = text.indexOf(quote, start + 1)
  ) {
    const end = start + quote.length;
    const context =
      sharedSuffixLength(text.slice(0, start), prefix) +
      sharedPrefixLength(text.slice(end), suffix);
    if (context < minContext) {
      continue;
    }
    const line = lineAt(start);
    const distance =
      passage.line_hint === null || line === null
        ? 0
        : Math.abs(line - passage.line_hint);
    if (
      best === null ||
      context > best.context ||
      (context === best.context && distance < best.distance)
    ) {
      best = { start, end, context, distance };
    }
  }
  return best === null ? null : { start: best.start, end: best.end };
}

function sharedPrefixLength(a, b) {
  let length = 0;
  while (length < a.length && length < b.length && a[length] === b[length]) {
    length += 1;
  }
  return length;
}

function sharedSuffixLength(a, b) {
  let length = 0;
  while (
    length < a.length &&
    length < b.length &&
    a[a.length - 1 - length] === b[b.length - 1 - length]
  ) {
    length += 1;
  }
  return length;
}
