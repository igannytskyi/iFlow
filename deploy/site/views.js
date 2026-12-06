// The views of the path a change takes, one at a time on the page's
// canvas, with a switch between them; the one chosen is remembered by
// this browser.
(() => {
  "use strict";

  const views = window.IFLOW_VIEWS || {};
  const names = Object.keys(views);
  const canvas = document.getElementById("view");
  const tallyEl = document.getElementById("tally");
  const hintEl = document.getElementById("hint");
  const switchEl = document.getElementById("views");
  const KEY = "iflow.view";

  let stop = null;
  let cells = {};

  function show(name) {
    const v = views[name];
    if (!v) return;
    if (stop) stop();
    try { localStorage.setItem(KEY, name); } catch (_) { /* a browser that keeps nothing */ }
    hintEl.textContent = v.hint;
    tallyEl.replaceChildren();
    cells = {};
    for (const [key, label] of v.tally) {
      const span = document.createElement("span");
      const b = document.createElement("b");
      b.className = key;
      b.textContent = "0";
      span.append(b, " " + label);
      tallyEl.append(span);
      cells[key] = b;
    }
    for (const button of switchEl.children) button.setAttribute("aria-pressed", String(button.dataset.view === name));
    stop = v.start(canvas, (key, value) => {
      const b = cells[key];
      const text = String(value);
      if (b && b.textContent !== text) b.textContent = text;
    });
  }

  for (const name of names) {
    const button = document.createElement("button");
    button.type = "button";
    button.dataset.view = name;
    button.textContent = views[name].label;
    // The switch is not the canvas: a press on it hands no intent.
    button.addEventListener("click", (e) => { e.stopPropagation(); show(name); });
    switchEl.append(button);
  }

  let first = names[0];
  try {
    const kept = localStorage.getItem(KEY);
    if (kept && views[kept]) first = kept;
  } catch (_) { /* a browser that keeps nothing */ }
  show(first);
})();
