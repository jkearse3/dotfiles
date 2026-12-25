// Draws the page's Mermaid diagrams, then shows the document's comments beside
// it and lets the reader add, resolve, reopen, and delete them. Clicking an
// image opens it in a full-window viewer. The server answers the document's URL
// with the query margin=comments (see internal/server/pages.go).
// anchor.js, loaded before this script, finds each commented passage.

const COMMENTS_URL = `${location.pathname}?margin=comments`;
const PROMPT_URL = `${location.pathname}?margin=prompt`;
const QUOTE_PREVIEW_LENGTH = 160;

const documentElement = document.querySelector(".margin-document");
const sidebar = document.querySelector(".margin-comments");

let comments = [];
let draft = null;
let errorMessage = null;

(async () => {
  await drawDiagrams();
  documentElement.addEventListener("click", viewClickedImage);
  document.addEventListener("mouseup", offerCommentOnSelection);
  await loadComments();
})();

// A fence that fails to parse keeps its source and shows the parser's error
// above it, so one bad diagram never hides the page.
async function drawDiagrams() {
  if (typeof mermaid === "undefined") {
    return;
  }
  // Grayscale and monospace, to match page.css.
  mermaid.initialize({
    startOnLoad: false,
    theme: "base",
    themeVariables: {
      darkMode: true,
      dropShadow: "none",
      useGradient: false,
      background: "#0f0f0f",
      fontFamily: getComputedStyle(document.body).fontFamily,
      fontSize: "14px",
      primaryColor: "#161616",
      primaryTextColor: "#c8c8c8",
      primaryBorderColor: "#808080",
      secondaryColor: "#1f1f1f",
      tertiaryColor: "#161616",
      lineColor: "#808080",
      textColor: "#c8c8c8",
      mainBkg: "#161616",
      nodeBorder: "#808080",
      clusterBkg: "#121212",
      clusterBorder: "#3a3a3a",
      edgeLabelBackground: "#0f0f0f",
      noteBkgColor: "#1f1f1f",
      noteTextColor: "#c8c8c8",
      noteBorderColor: "#3a3a3a",
      actorBkg: "#161616",
      actorBorder: "#808080",
      actorTextColor: "#c8c8c8",
      signalColor: "#c8c8c8",
      signalTextColor: "#c8c8c8",
    },
  });

  const fences = document.querySelectorAll("pre.mermaid");
  for (const [index, fence] of fences.entries()) {
    const source = fence.textContent;
    const id = `margin-mermaid-${index}`;
    try {
      const { svg } = await mermaid.render(id, source);
      fence.innerHTML = svg;
    } catch (error) {
      // A failed render can leave its scratch element in the body.
      document.getElementById(`d${id}`)?.remove();
      const message = document.createElement("div");
      message.className = "mermaid-error";
      message.textContent = `Mermaid could not draw this diagram: ${error?.message ?? error}`;
      fence.classList.add("mermaid-failed");
      fence.before(message);
    }
  }
}

// --- Talking to the server ---------------------------------------------------

async function loadComments() {
  await request(fetch(COMMENTS_URL, { cache: "no-store" }));
}

async function changeComments(change) {
  await request(
    fetch(COMMENTS_URL, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(change),
    }),
  );
}

// Applies the server's answer: the comments as they now are, or an error.
async function request(pending) {
  try {
    const response = await pending;
    const answer = await response.json();
    if (!response.ok) {
      errorMessage = answer.error ?? `The server answered ${response.status}.`;
    } else {
      comments = answer.comments;
      errorMessage = null;
    }
  } catch (error) {
    errorMessage = `margin is not reachable; is it still running? (${error})`;
  }
  render();
}

// --- The document's text ------------------------------------------------------

// The document's text nodes in order, outside diagrams and their errors, with
// each node's offset in their concatenation. Quotes and offsets refer to this
// text, so they do not depend on how the browser serializes a selection.
function indexText() {
  const nodes = [];
  let text = "";
  const walker = document.createTreeWalker(
    documentElement,
    NodeFilter.SHOW_TEXT,
    {
      acceptNode: (node) =>
        node.parentElement.closest("pre.mermaid, .mermaid-error")
          ? NodeFilter.FILTER_REJECT
          : NodeFilter.FILTER_ACCEPT,
    },
  );
  for (let node = walker.nextNode(); node !== null; node = walker.nextNode()) {
    nodes.push({ node, start: text.length });
    text += node.data;
  }
  return { nodes, text };
}

// The offset in the indexed text of the DOM point (container, offset).
function textOffset(index, container, offset) {
  const point = document.createRange();
  point.setStart(container, offset);
  for (const entry of index.nodes) {
    if (entry.node === container) {
      return entry.start + offset;
    }
    if (point.comparePoint(entry.node, 0) >= 0) {
      return entry.start;
    }
  }
  return index.text.length;
}

function sourceLineAt(index, offset) {
  const entry = index.nodes.findLast((candidate) => candidate.start <= offset);
  const block = entry?.node.parentElement.closest("[data-source-line]");
  return block ? Number(block.dataset.sourceLine) : null;
}

// --- Highlights ---------------------------------------------------------------

function clearHighlights() {
  for (const mark of documentElement.querySelectorAll(
    "mark.margin-highlight",
  )) {
    mark.replaceWith(...mark.childNodes);
  }
  documentElement.normalize();
}

// Wraps the indexed text [start, end) in marks for comment ID. Whitespace
// between blocks is left alone, so tables and lists keep a valid structure.
function highlight(start, end, id) {
  const index = indexText();
  const marks = [];
  for (const { node, start: nodeStart } of index.nodes) {
    const nodeEnd = nodeStart + node.data.length;
    if (nodeEnd <= start || nodeStart >= end) {
      continue;
    }
    let segment = node;
    if (start > nodeStart) {
      segment = segment.splitText(start - nodeStart);
    }
    if (end < nodeEnd) {
      segment.splitText(end - Math.max(start, nodeStart));
    }
    if (segment.data.trim() === "") {
      continue;
    }
    const mark = document.createElement("mark");
    mark.className = "margin-highlight";
    mark.dataset.commentId = id;
    segment.replaceWith(mark);
    mark.append(segment);
    marks.push(mark);
  }
  return marks;
}

// --- Selecting text to comment on ---------------------------------------------

function offerCommentOnSelection(event) {
  if (event.target.closest(".margin-comments, .margin-comment-button")) {
    return;
  }
  document.querySelector(".margin-comment-button")?.remove();

  const selection = window.getSelection();
  if (selection.isCollapsed || selection.rangeCount === 0) {
    return;
  }
  const range = selection.getRangeAt(0);
  if (!documentElement.contains(range.commonAncestorContainer)) {
    return;
  }

  const index = indexText();
  const start = textOffset(index, range.startContainer, range.startOffset);
  const end = textOffset(index, range.endContainer, range.endOffset);
  const quote = index.text.slice(start, end);
  if (quote.trim() === "") {
    return;
  }

  const button = document.createElement("button");
  button.type = "button";
  button.className = "margin-comment-button";
  button.textContent = "Comment";
  const box = range.getBoundingClientRect();
  button.style.top = `${window.scrollY + box.bottom + 6}px`;
  button.style.left = `${window.scrollX + box.left}px`;
  button.addEventListener("click", () => {
    button.remove();
    draft = {
      ...quoteWithContext(index.text, start, end),
      line_hint: sourceLineAt(index, start),
    };
    render();
    sidebar.querySelector("textarea")?.focus();
  });
  document.body.append(button);
}

// --- The image viewer --------------------------------------------------------

// Opens an image that is not already a link in a modal viewer: fitted to the
// window first, then at its full size, centered on the clicked point, with
// each click on it. Escape, the close button, or a click beside the image
// closes the viewer.
function viewClickedImage(event) {
  const image = event.target.closest("img");
  if (image === null || image.closest("a") !== null) {
    return;
  }

  const viewer = element("dialog", "margin-viewer");
  viewer.setAttribute("aria-label", image.alt || "Image");
  const bar = element("div", "margin-viewer-bar");
  const caption = element("span", "margin-viewer-caption", image.alt);
  const sizeToggle = element("button", "margin-viewer-size", "Full size");
  sizeToggle.type = "button";
  const original = element("a", "margin-viewer-original", "Open original");
  original.href = image.currentSrc || image.src;
  original.target = "_blank";
  original.rel = "noopener";
  const close = element("button", "margin-viewer-close", "Close");
  close.type = "button";
  bar.append(caption, sizeToggle, original, close);

  const stage = element("div", "margin-viewer-stage");
  const picture = element("img");
  picture.src = image.currentSrc || image.src;
  picture.alt = image.alt;
  stage.append(picture);
  viewer.append(bar, stage);

  const setFullSize = (fullSize, focus) => {
    stage.classList.toggle("margin-viewer-full", fullSize);
    sizeToggle.textContent = fullSize ? "Fit" : "Full size";
    if (fullSize && focus !== undefined) {
      stage.scrollLeft = focus.x * picture.naturalWidth - stage.clientWidth / 2;
      stage.scrollTop =
        focus.y * picture.naturalHeight - stage.clientHeight / 2;
    }
  };
  picture.addEventListener("click", (click) => {
    if (stage.classList.contains("margin-viewer-full")) {
      setFullSize(false);
      return;
    }
    // Fitted, the drawn image is letterboxed inside the element's box.
    const bounds = picture.getBoundingClientRect();
    const scale = Math.min(
      bounds.width / picture.naturalWidth,
      bounds.height / picture.naturalHeight,
    );
    const drawnWidth = picture.naturalWidth * scale;
    const drawnHeight = picture.naturalHeight * scale;
    const left = bounds.left + (bounds.width - drawnWidth) / 2;
    const top = bounds.top + (bounds.height - drawnHeight) / 2;
    const x = (click.clientX - left) / drawnWidth;
    const y = (click.clientY - top) / drawnHeight;
    if (x < 0 || x > 1 || y < 0 || y > 1) {
      viewer.close();
      return;
    }
    setFullSize(true, { x, y });
  });
  sizeToggle.addEventListener("click", () =>
    setFullSize(!stage.classList.contains("margin-viewer-full"), {
      x: 0.5,
      y: 0.5,
    }),
  );
  close.addEventListener("click", () => viewer.close());
  stage.addEventListener("click", (click) => {
    if (click.target === stage) {
      viewer.close();
    }
  });
  viewer.addEventListener("close", () => viewer.remove());

  document.body.append(viewer);
  viewer.showModal();
}

// --- The sidebar --------------------------------------------------------------

function render() {
  clearHighlights();
  const placed = new Map();
  for (const comment of comments) {
    if (comment.status !== "open") {
      continue;
    }
    const index = indexText();
    const found = locateQuote(index.text, comment, (offset) =>
      sourceLineAt(index, offset),
    );
    if (found !== null) {
      placed.set(comment.id, highlight(found.start, found.end, comment.id));
    }
  }
  renderSidebar(placed);
}

function renderSidebar(placed) {
  sidebar.replaceChildren();

  const header = element("div", "margin-comments-header");
  header.append(element("h2", "margin-comments-heading", "Comments"));
  if (comments.some((comment) => comment.status === "open")) {
    const copy = element("button", "margin-copy", "Copy message");
    copy.type = "button";
    copy.title = "Copy the open comments as one message for your agent";
    copy.addEventListener("click", () => copyMessage(copy));
    header.append(copy);
  }
  sidebar.append(header);

  if (errorMessage !== null) {
    sidebar.append(element("p", "margin-error", errorMessage));
  }
  if (draft !== null) {
    sidebar.append(draftForm());
  }

  const open = comments.filter((comment) => comment.status === "open");
  const resolved = comments.filter((comment) => comment.status === "resolved");
  const stale = open.filter((comment) => !placed.has(comment.id));
  const anchored = open.filter((comment) => placed.has(comment.id));

  if (comments.length === 0 && draft === null) {
    sidebar.append(
      element(
        "p",
        "margin-hint",
        "Select text in the document to comment on it.",
      ),
    );
  }
  for (const comment of anchored) {
    sidebar.append(commentCard(comment, placed.get(comment.id)));
  }
  if (stale.length > 0) {
    sidebar.append(element("h3", "margin-section", "Passage no longer found"));
    for (const comment of stale) {
      sidebar.append(commentCard(comment, []));
    }
  }
  if (resolved.length > 0) {
    sidebar.append(element("h3", "margin-section", "Resolved"));
    for (const comment of resolved) {
      sidebar.append(commentCard(comment, []));
    }
  }
}

// Copies the message `margin prompt` prints. The clipboard write starts
// inside the click and receives the text when it arrives, since some browsers
// refuse a write that starts after an await.
async function copyMessage(button) {
  const message = fetch(PROMPT_URL, { cache: "no-store" }).then(
    async (response) => {
      if (!response.ok) {
        const answer = await response.json();
        throw new Error(
          answer.error ?? `The server answered ${response.status}.`,
        );
      }
      return new Blob([await response.text()], { type: "text/plain" });
    },
  );
  try {
    await navigator.clipboard.write([
      new ClipboardItem({ "text/plain": message }),
    ]);
    button.textContent = "Copied";
    setTimeout(() => {
      button.textContent = "Copy message";
    }, 1500);
  } catch (error) {
    errorMessage = `Could not copy the message: ${error?.message ?? error}`;
    render();
  }
}

function draftForm() {
  const form = element("form", "margin-card margin-draft");
  form.append(element("blockquote", "margin-quote", preview(draft.quote)));
  const body = element("textarea");
  body.rows = 4;
  body.placeholder = "Comment";
  body.required = true;
  form.append(body);

  const actions = element("div", "margin-actions");
  const save = element("button", null, "Save");
  save.type = "submit";
  const cancel = element("button", null, "Cancel");
  cancel.type = "button";
  cancel.addEventListener("click", () => {
    draft = null;
    render();
  });
  actions.append(save, cancel);
  form.append(actions);

  form.addEventListener("submit", async (event) => {
    event.preventDefault();
    if (body.value.trim() === "") {
      return;
    }
    const comment = { ...draft, body: body.value };
    await changeComments({ action: "add", comment });
    if (errorMessage === null) {
      draft = null;
      window.getSelection().removeAllRanges();
      render();
    }
  });
  return form;
}

function commentCard(comment, marks) {
  const card = element("article", `margin-card margin-${comment.status}`);
  card.append(element("blockquote", "margin-quote", preview(comment.quote)));
  card.append(element("p", "margin-body", comment.body));

  const actions = element("div", "margin-actions");
  const nextStatus = comment.status === "open" ? "resolved" : "open";
  const toggle = element(
    "button",
    null,
    comment.status === "open" ? "Resolve" : "Reopen",
  );
  toggle.type = "button";
  toggle.addEventListener("click", () =>
    changeComments({
      action: "set-status",
      id: comment.id,
      status: nextStatus,
    }),
  );
  const remove = element("button", null, "Delete");
  remove.type = "button";
  remove.addEventListener("click", () => {
    if (confirm("Delete this comment?")) {
      changeComments({ action: "delete", id: comment.id });
    }
  });
  actions.append(toggle, remove);
  card.append(actions);

  if (marks.length > 0) {
    card.classList.add("margin-anchored");
    card.addEventListener("click", (event) => {
      if (event.target.closest("button")) {
        return;
      }
      marks[0].scrollIntoView({ behavior: "smooth", block: "center" });
      for (const mark of marks) {
        mark.classList.remove("margin-flash");
        void mark.offsetWidth;
        mark.classList.add("margin-flash");
      }
    });
  }
  return card;
}

function preview(quote) {
  const collapsed = quote.replace(/\s+/g, " ").trim();
  return collapsed.length > QUOTE_PREVIEW_LENGTH
    ? `${collapsed.slice(0, QUOTE_PREVIEW_LENGTH)}…`
    : collapsed;
}

function element(tag, className, text) {
  const created = document.createElement(tag);
  if (className) {
    created.className = className;
  }
  if (text !== undefined) {
    created.textContent = text;
  }
  return created;
}
