// Finding a commented passage again after its document changed. The page
// (page.js) uses these on the text of its rendered document; nothing here
// touches the DOM, so the tests of internal/comment run it under Node. passage.go
// there applies locateQuote's rule to the Markdown source; change both together.

// Characters kept on each side of a quote to tell repeated passages apart.
const CONTEXT_LENGTH = 32;
// Characters of stored context, white space aside, that an occurrence must
// still match to count as the commented passage, unless less was stored. A rewritten passage then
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
//
// White space neither has to match nor counts as context: how a page breaks
// its lines between blocks is up to the renderer.
function locateQuote(text, passage, lineAt) {
  const quote = withoutSpace(passage.quote);
  const prefix = withoutSpace(passage.prefix);
  const suffix = withoutSpace(passage.suffix);
  if (quote === "") {
    return null;
  }
  const chars = withoutSpace(text);
  const offsets = Array.from(text.matchAll(/\S/g), (match) => match.index);
  const minContext = Math.min(
    MIN_MATCHED_CONTEXT,
    prefix.length + suffix.length,
  );
  let best = null;
  for (
    let index = chars.indexOf(quote);
    index !== -1;
    index = chars.indexOf(quote, index + 1)
  ) {
    const start = offsets[index];
    const end = offsets[index + quote.length - 1] + 1;
    const context =
      sharedSuffixLength(chars.slice(0, index), prefix) +
      sharedPrefixLength(chars.slice(index + quote.length), suffix);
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

function withoutSpace(text) {
  return text.replace(/\s/g, "");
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
