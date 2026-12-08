// Draws each Mermaid fence. A fence that fails to parse keeps its source and
// shows the parser's error above it, so one bad diagram never hides the page.
(async () => {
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
})();
