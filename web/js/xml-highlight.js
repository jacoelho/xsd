const delimitedConstructs = [
  { opener: "<!--", terminator: "-->", tokenClass: "tok-comment" },
  { opener: "<![CDATA[", terminator: "]]>", tokenClass: "tok-decl" },
  { opener: "<?", terminator: "?>", tokenClass: "tok-punc" },
];

const maxHighlightSpans = 20_000;
const spanLimit = Symbol("highlight span limit");

// highlightXML returns HTML that shows text with its comments, CDATA sections,
// processing instructions and tags in spans of the token classes the page
// styles. An opener without its terminator is character data. The scan is
// linear and returns null when the page should display plain text instead.
export function highlightXML(text) {
  let remaining = maxHighlightSpans;
  function span(tokenClass, value) {
    if (remaining === 0) throw spanLimit;
    remaining--;
    return `<span class="${tokenClass}">${escapeHTML(value)}</span>`;
  }
  try {
    return highlightMarkup(text, span);
  } catch (err) {
    if (err === spanLimit) return null;
    throw err;
  }
}

function highlightMarkup(text, span) {
  const nextOpener = forwardSearch(text, "<");
  const nextTagEnd = forwardSearch(text, ">");
  const nextTerminator = delimitedConstructs.map(({ terminator }) => forwardSearch(text, terminator));
  let out = "";
  let pending = 0;
  let open = nextOpener(0);
  while (open !== -1) {
    let end = -1;
    let markup = "";
    const kind = delimitedConstructs.findIndex(({ opener }) => text.startsWith(opener, open));
    if (kind !== -1) {
      const { opener, terminator, tokenClass } = delimitedConstructs[kind];
      const terminatorStart = nextTerminator[kind](open + opener.length);
      if (terminatorStart !== -1) {
        end = terminatorStart + terminator.length;
        markup = span(tokenClass, text.slice(open, end));
      }
    } else {
      const tagEnd = nextTagEnd(open + 1);
      const nested = nextOpener(open + 1);
      if (tagEnd > open + 1 && (nested === -1 || nested > tagEnd)) {
        end = tagEnd + 1;
        markup = highlightTag(text.slice(open + 1, tagEnd), span);
      }
    }
    if (end === -1) {
      open = nextOpener(open + 1);
      continue;
    }
    out += escapeHTML(text.slice(pending, open)) + markup;
    pending = end;
    open = nextOpener(end);
  }
  return out + escapeHTML(text.slice(pending));
}

// forwardSearch returns a search for needle at or after a start offset. The
// start offsets of successive calls must not decrease: a result at or after
// the next start is still the answer, and none found stays none, so all calls
// together read text once.
function forwardSearch(text, needle) {
  let found = text.indexOf(needle);
  return (start) => {
    if (found !== -1 && found < start) found = text.indexOf(needle, start);
    return found;
  };
}

function highlightTag(body, span) {
  const nameStart = body.startsWith("/") ? 1 : 0;
  let nameEnd = nameStart;
  while (nameEnd < body.length && !endsTagName(body[nameEnd])) nameEnd++;
  if (nameEnd === nameStart) return span("tok-punc", `<${body}>`);

  let closeStart = body.length;
  if (closeStart > nameEnd && body[closeStart - 1] === "?") closeStart--;
  if (closeStart > nameEnd && body[closeStart - 1] === "/") closeStart--;
  return span("tok-punc", "<" + body.slice(0, nameStart)) +
    span("tok-tag", body.slice(nameStart, nameEnd)) +
    highlightAttributes(body.slice(nameEnd, closeStart), span) +
    span("tok-punc", body.slice(closeStart) + ">");
}

function highlightAttributes(text, span) {
  let out = "";
  let pending = 0;
  let at = 0;
  while (at < text.length) {
    if (!startsAttributeName(text[at])) {
      at++;
      continue;
    }
    let nameEnd = at + 1;
    while (continuesAttributeName(text[nameEnd])) nameEnd++;
    const equals = skipSpace(text, nameEnd);
    const quote = text[equals] === "=" ? skipSpace(text, equals + 1) : -1;
    const valueEnd = text[quote] === '"' || text[quote] === "'" ? text.indexOf(text[quote], quote + 1) : -1;
    if (valueEnd === -1) {
      // Every later start in this name meets the same missing value.
      at = nameEnd;
      continue;
    }
    out += highlightPunctuation(text.slice(pending, at), span) +
      span("tok-attr", text.slice(at, nameEnd)) +
      span("tok-punc", text.slice(nameEnd, quote)) +
      span("tok-string", text.slice(quote, valueEnd + 1));
    pending = at = valueEnd + 1;
  }
  return out + highlightPunctuation(text.slice(pending), span);
}

function highlightPunctuation(text, span) {
  let out = "";
  let pending = 0;
  for (const match of text.matchAll(/[/?=]/g)) {
    out += escapeHTML(text.slice(pending, match.index)) + span("tok-punc", match[0]);
    pending = match.index + 1;
  }
  return out + escapeHTML(text.slice(pending));
}

function skipSpace(text, at) {
  while (isSpace(text[at])) at++;
  return at;
}

function isSpace(ch) {
  return ch === " " || ch === "\t" || ch === "\n" || ch === "\r";
}

function endsTagName(ch) {
  return isSpace(ch) || ch === "/" || ch === "?";
}

function startsAttributeName(ch) {
  return ch >= "a" && ch <= "z" || ch >= "A" && ch <= "Z" || ch === "_" || ch === ":";
}

function continuesAttributeName(ch) {
  return startsAttributeName(ch) || ch >= "0" && ch <= "9" || ch === "." || ch === "-";
}

function escapeHTML(text) {
  return text.replaceAll("&", "&amp;").replaceAll("<", "&lt;").replaceAll(">", "&gt;");
}
