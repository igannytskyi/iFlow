// The path of a change, drawn as a loom. A change is woven: its criteria
// are the weft, laid first, and the units of its plan the warp; the gate
// admits it, the shuttle weaves it row by row, the arbiters check it
// criterion by criterion — what fails is unpicked and woven again — and
// what holds is cut off and laid in the quilt of what landed. A click
// finishes the change on the loom and hands it the next intent.
(() => {
  "use strict";

  // start draws the loom on canvas, telling the tally through tell, until
  // the stop it returns is called.
  function start(canvas, tell) {
    const ctx = canvas.getContext("2d");
    const still = matchMedia("(prefers-reduced-motion: reduce)").matches;
    const SANS = "ui-sans-serif, -apple-system, system-ui, sans-serif";
    const MONO = "ui-monospace, SFMono-Regular, Menlo, monospace";

    const PHASES = ["Intent", "Work", "Admission", "Execution", "Assurance", "Landing"];
    const CHANGES = [
      { intent: "make the greeting shoutable",
        criteria: ["a shouted greeting is in capitals", "a spoken one is as it was", "nothing else moves"],
        units: ["greet.go", "shout_test.go"] },
      { intent: "retry the upload on a dropped connection",
        criteria: ["a dropped upload is tried again", "three tries at most", "the user sees why it failed", "no upload is sent twice"],
        units: ["upload.go", "retry.go", "upload_test.go"] },
      { intent: "cache the exchange rates for an hour",
        criteria: ["a rate is fetched once an hour", "a stale rate is never shown", "the cache survives a restart"],
        units: ["rates.go", "cache.go", "rates_test.go"] },
      { intent: "say why the import failed",
        criteria: ["every failure names its line", "the file is left untouched", "a good file imports as before"],
        units: ["import.go", "errors.go"] },
      { intent: "split the settings into sections",
        criteria: ["each setting is in one section", "the saved file still reads", "nothing is renamed"],
        units: ["settings.go", "view.go", "settings_test.go"] },
      { intent: "stop an agent that stalls",
        criteria: ["20 minutes without a change ends it", "its work so far is kept", "the person is told", "a busy agent is never cut"],
        units: ["agent.go", "watch.go", "agent_test.go"] },
    ];
    // How the warp crosses the weft: whether the warp lies over at a cell.
    const WEAVES = [
      (r, c) => (r + c) % 2 === 0,                 // plain
      (r, c) => (c + r) % 4 < 2,                   // twill, two over two
      (r, c) => (c - r + 64) % 4 !== 0,            // twill, three over one
      (r, c) => ((r >> 1) + (c >> 1)) % 2 === 0,   // basket
      (r, c) => Math.abs(((c + r) % 8) - 4) < 2,   // a broken twill
    ];
    // When a change's phases end, in seconds from its start.
    const T = { type: 1.6, weft: 2.8, warp: 3.8, gate: 4.6, weave: 8.4, check: 11.2, land: 12.4 };
    const WEFT = 6, WARP = 8; // threads to a criterion, and to a unit

    let w = 0, h = 0, dpr = 1;
    let area = { x: 0, y: 0, w: 0, h: 0 };
    let n = 0;           // how many changes have begun
    let cur = null;      // the change on the loom
    let quilt = [];      // what landed, newest first: { img, hash }
    const tally = { landed: 0, back: 0 };
    let skip = false;

    function size() {
      dpr = Math.min(window.devicePixelRatio || 1, 2);
      const r = canvas.getBoundingClientRect();
      w = r.width; h = r.height;
      canvas.width = Math.round(w * dpr);
      canvas.height = Math.round(h * dpr);
      ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
      area = w < 820
        ? { x: 20, y: h * 0.44, w: w - 40, h: h * 0.36 }
        : { x: w * 0.47, y: h * 0.15, w: Math.min(w * 0.49, 760), h: h * 0.56 };
      quilt = quilt.map((q) => ({ ...q, img: swatch(q.c) }));
    }

    function pick(i) {
      const c = CHANGES[i % CHANGES.length];
      const hue = (i * 67 + 190) % 360;
      // A criterion fails its first check now and then, and is woven again.
      const fails = i % 3 === 1 ? (i * 7) % c.criteria.length : -1;
      const hash = ((Math.imul(i + 1, 2654435761)) >>> 0).toString(16).padStart(8, "0").slice(0, 7);
      return { ...c, rows: c.criteria.length * WEFT, cols: c.units.length * WARP, fails, hash,
        weave: WEAVES[i % WEAVES.length],
        // Two threads of near hues, one light and one deep: a cloth that
        // stays clear when it is small.
        warp: `hsl(${hue} 55% 62%)`, warpDark: `hsl(${hue} 38% 30%)`, warpHi: `hsl(${hue} 70% 78%)`,
        weft: `hsl(${(hue + 38) % 360} 45% 40%)`, weftDark: `hsl(${(hue + 38) % 360} 38% 22%)`,
        weftHi: `hsl(${(hue + 38) % 360} 55% 54%)`,
        start: 0, sentBack: false };
    }

    // geometry is where c's cloth lies on the loom, and the size of a cell:
    // room is left on its left for the criteria and above it for the units.
    function geometry(c) {
      const label = Math.min(area.w * 0.42, 250);
      const s = Math.max(4, Math.floor(Math.min((area.w - label - 16) / c.cols, (area.h - 96) / c.rows, 18)));
      return { s, x: area.x + label + 16, y: area.y + 78 };
    }

    // cell draws one crossing: the thread that lies under, in shade, and
    // over it the one that lies over, lit along its middle.
    function cell(g, x, y, s, over, c) {
      const tw = s * 0.74, off = (s - tw) / 2;
      const weft = () => { g.fillRect(x, y + off, s, tw); };
      const warp = () => { g.fillRect(x + off, y, tw, s); };
      if (over) {
        g.fillStyle = c.weftDark; weft();
        g.fillStyle = c.warp; warp();
        g.fillStyle = c.warpHi; g.fillRect(x + s / 2 - tw * 0.12, y, tw * 0.24, s);
      } else {
        g.fillStyle = c.warpDark; warp();
        g.fillStyle = c.weft; weft();
        g.fillStyle = c.weftHi; g.fillRect(x, y + s / 2 - tw * 0.12, s, tw * 0.24);
      }
    }

    function cloth(g, c, s) {
      for (let r = 0; r < c.rows; r++)
        for (let k = 0; k < c.cols; k++) cell(g, k * s, r * s, s, c.weave(r, k), c);
    }

    // swatch is c's cloth as it landed, kept as a picture for the quilt.
    function swatch(c) {
      const s = QUILT.s, img = document.createElement("canvas");
      img.width = Math.ceil(c.cols * s * dpr); img.height = Math.ceil(c.rows * s * dpr);
      const g = img.getContext("2d");
      g.scale(dpr, dpr);
      cloth(g, c, s);
      return img;
    }

    const ease = (t) => (t < 0 ? 0 : t > 1 ? 1 : t * t * (3 - 2 * t));
    const span = (t, a, b) => Math.min(Math.max((t - a) / (b - a), 0), 1);

    function phaseAt(t) {
      if (t < T.type) return 0;
      if (t < T.warp) return 1;
      if (t < T.gate) return 2;
      if (t < T.weave) return 3;
      if (t < T.check) return 4;
      return 5;
    }

    // drawRail is the six phases, the one the change is in lit; where there
    // is no room for every name, the phases are dots and the one lit is named.
    function drawRail(t) {
      const p = phaseAt(t);
      ctx.font = `12px ${SANS}`;
      ctx.textAlign = "left";
      const wide = area.w >= 560;
      const gap = wide ? Math.min(area.w / 6, 120) : 14;
      for (let i = 0; i < PHASES.length; i++) {
        const x = area.x + i * gap, y = area.y;
        ctx.fillStyle = i < p ? "rgba(143, 240, 176, 0.9)" : i === p ? "#fff" : "rgba(139, 147, 167, 0.5)";
        ctx.beginPath(); ctx.arc(x + 4, y - 4, i === p ? 3.5 : 2.5, 0, Math.PI * 2); ctx.fill();
        if (wide) ctx.fillText(PHASES[i], x + 14, y);
      }
      if (!wide) {
        ctx.fillStyle = "#fff";
        ctx.fillText(PHASES[p], area.x + PHASES.length * gap + 8, area.y);
      }
    }

    function drawChange(c, t) {
      const g = geometry(c), s = g.s;
      const cw = c.cols * s, ch = c.rows * s;

      // The intent, typed.
      const typed = c.intent.slice(0, Math.ceil(c.intent.length * span(t, 0.1, T.type - 0.2)));
      ctx.font = `15px ${MONO}`;
      ctx.textAlign = "left";
      ctx.fillStyle = "#e8ecf4";
      ctx.fillText("“" + typed + (t < T.type ? ((t * 3 | 0) % 2 ? "▍" : "") : "”"), area.x, area.y + 36);

      // Landing: the cloth is cut off and laid in the quilt.
      if (t >= T.check) {
        const cut = ease(span(t, T.check + 0.2, T.land));
        const q = quiltSlot(0);
        const k = 1 - cut * (1 - QUILT.s / s);
        ctx.save();
        ctx.translate(g.x + (q.x - g.x) * cut, g.y + (q.y - g.y) * cut);
        ctx.scale(k, k);
        cloth(ctx, c, s);
        ctx.restore();
        ctx.font = `13px ${MONO}`;
        ctx.fillStyle = `rgba(143, 240, 176, ${1 - cut})`;
        ctx.fillText("landed · " + c.hash, g.x, g.y + ch + 28);
        labels(c, g, t, 1 - cut);
        return;
      }
      labels(c, g, t, 1);

      // The weft, laid: a band of threads for each criterion.
      const rowsIn = span(t, T.type, T.weft);
      ctx.lineWidth = 1;
      for (let i = 0; i < c.criteria.length; i++) {
        const shown = ease(span(rowsIn, i / c.criteria.length, (i + 1) / c.criteria.length));
        if (shown <= 0) continue;
        ctx.strokeStyle = c.weftDark;
        for (let k = 0; k < WEFT; k++) {
          const y = g.y + (i * WEFT + k + 0.5) * s;
          ctx.beginPath(); ctx.moveTo(g.x - 8, y); ctx.lineTo(g.x - 8 + (cw + 16) * shown, y); ctx.stroke();
        }
      }

      // The warp, hung: a band for each unit of the plan.
      const colsIn = span(t, T.weft, T.warp);
      for (let j = 0; j < c.units.length; j++) {
        const shown = ease(span(colsIn, j / c.units.length, (j + 1) / c.units.length));
        if (shown <= 0) continue;
        ctx.strokeStyle = c.warpDark;
        for (let k = 0; k < WARP; k++) {
          const x = g.x + (j * WARP + k + 0.5) * s;
          ctx.beginPath(); ctx.moveTo(x, g.y - 8); ctx.lineTo(x, g.y - 8 + (ch + 16) * shown); ctx.stroke();
        }
      }

      // Admission: the gate passes down the loom.
      const gate = span(t, T.warp, T.gate);
      if (gate > 0 && gate < 1) {
        const y = g.y - 10 + (ch + 20) * ease(gate);
        const grad = ctx.createLinearGradient(0, y - 22, 0, y);
        grad.addColorStop(0, "rgba(127, 227, 255, 0)");
        grad.addColorStop(1, "rgba(127, 227, 255, 0.6)");
        ctx.fillStyle = grad;
        ctx.fillRect(g.x - 12, y - 22, cw + 24, 22);
      }
      if (t >= T.gate - 0.3 && t < T.weave) {
        ctx.font = `12px ${SANS}`;
        ctx.fillStyle = `rgba(127, 227, 255, ${0.9 * span(t, T.gate - 0.3, T.gate)})`;
        ctx.fillText("admitted by the gate", g.x, g.y + ch + 28);
      }

      // Execution: the shuttle weaves, row by row; a band sent back is
      // unpicked and woven again.
      const woven = span(t, T.gate, T.weave) * c.rows;
      const redo = reweave(c, t);
      for (let r = 0; r < c.rows; r++) {
        let upto = r < Math.floor(woven) ? c.cols : r === Math.floor(woven) ? Math.floor((woven % 1) * c.cols) : 0;
        if (redo && Math.floor(r / WEFT) === c.fails) upto = Math.min(upto, Math.round(redo(r) * c.cols));
        for (let col = 0; col < upto; col++) cell(ctx, g.x + col * s, g.y + r * s, s, c.weave(r, col), c);
        if (upto > 0 && upto < c.cols) {
          ctx.fillStyle = "#fff";
          ctx.fillRect(g.x + upto * s + 1, g.y + r * s + s * 0.15, Math.max(4, s * 1.8), s * 0.7);
        }
      }

      // Assurance: each criterion's band is read in its turn.
      if (t >= T.weave) {
        const i = checking(c, t);
        ctx.strokeStyle = "rgba(255, 255, 255, 0.6)";
        ctx.lineWidth = 1;
        ctx.strokeRect(g.x - 4.5, g.y + i * WEFT * s - 4.5, cw + 9, WEFT * s + 9);
        if (redo) {
          ctx.font = `12px ${SANS}`;
          ctx.fillStyle = "#c59bff";
          ctx.fillText("sent back with notes, and woven again", g.x, g.y + ch + 28);
        }
      }
    }

    // labels are the words of the criteria, beside their bands, as checked
    // so far, and the units' files over theirs.
    function labels(c, g, t, alpha) {
      const s = g.s;
      ctx.save();
      ctx.globalAlpha = alpha;
      ctx.font = `12.5px ${SANS}`;
      const rowsIn = span(t, T.type, T.weft);
      for (let i = 0; i < c.criteria.length; i++) {
        const shown = ease(span(rowsIn, i / c.criteria.length, (i + 1) / c.criteria.length));
        if (shown <= 0) continue;
        const state = criterionState(c, i, t);
        ctx.globalAlpha = alpha * shown;
        ctx.textAlign = "right";
        ctx.fillStyle = state === "fail" ? "#ffb547" : state === "ok" ? "#8ff0b0" : "rgba(232, 236, 244, 0.85)";
        const text = (state === "ok" ? "✓  " : state === "fail" ? "✗  " : "") + c.criteria[i];
        ctx.fillText(fit(text, g.x - area.x - 26), g.x - 20, g.y + (i * WEFT + WEFT / 2) * s + 4);
      }
      ctx.textAlign = "left";
      ctx.font = `11px ${MONO}`;
      const colsIn = span(t, T.weft, T.warp);
      for (let j = 0; j < c.units.length; j++) {
        const shown = ease(span(colsIn, j / c.units.length, (j + 1) / c.units.length));
        if (shown <= 0) continue;
        ctx.globalAlpha = alpha * shown;
        ctx.fillStyle = "rgba(232, 236, 244, 0.7)";
        ctx.fillText(fit(c.units[j], WARP * s - 4), g.x + j * WARP * s, g.y - 16);
      }
      ctx.restore();
    }

    // The check, in turns: each criterion takes one, and one that fails
    // takes a second, once it is woven again.
    const turns = (c) => c.criteria.length + (c.fails >= 0 ? 1 : 0);
    const turnAt = (c, t) => span(t, T.weave, T.check) * turns(c);
    // checking is the criterion read now.
    function checking(c, t) {
      const k = Math.min(Math.floor(turnAt(c, t)), turns(c) - 1);
      if (c.fails < 0 || k <= c.fails) return k;
      return k === c.fails + 1 ? c.fails : k - 1;
    }
    // criterionState is how criterion i stands at t: "", "fail" or "ok".
    function criterionState(c, i, t) {
      if (t < T.weave) return "";
      const at = turnAt(c, t), read = 0.7; // a turn's share spent reading
      const turn = c.fails < 0 || i < c.fails ? i : i === c.fails ? i : i + 1;
      if (i === c.fails) {
        if (at < i + read) return "";
        if (at < i + 1 + read) return "fail";
        return "ok";
      }
      return at >= turn + read ? "ok" : "";
    }
    // reweave is, while the failed band is being redone, how much of each of
    // its rows stands: unpicked, then woven again; null at other times.
    function reweave(c, t) {
      if (c.fails < 0) return null;
      const a = T.weave + (T.check - T.weave) * (c.fails + 0.75) / turns(c);
      const b = T.weave + (T.check - T.weave) * (c.fails + 1.6) / turns(c);
      if (t < a || t > b) return null;
      if (!c.sentBack) { c.sentBack = true; tally.back++; }
      const mid = a + (b - a) * 0.35;
      return (r) => {
        const k = (r % WEFT) / WEFT;
        return t < mid ? 1 - span(t, a + k * (mid - a) * 0.5, mid) : span(t, mid + k * (b - mid) * 0.3, b);
      };
    }

    function fit(text, room) {
      if (ctx.measureText(text).width <= room) return text;
      let t = text;
      while (t.length > 1 && ctx.measureText(t + "…").width > room) t = t.slice(0, -1);
      return t + "…";
    }

    // The quilt: what landed, newest first, in rows under the loom.
    const QUILT = { s: 2.5, size: 80, gap: 14 };
    function quiltSlot(i) {
      const per = Math.max(1, Math.floor((area.w + QUILT.gap) / (QUILT.size + QUILT.gap)));
      const top = area.y + area.h + 28;
      return { x: area.x + (i % per) * (QUILT.size + QUILT.gap), y: top + Math.floor(i / per) * (QUILT.size + 26) };
    }

    function drawQuilt(landing) {
      ctx.font = `10.5px ${MONO}`;
      ctx.textAlign = "left";
      for (let i = 0; i < quilt.length; i++) {
        const q = quiltSlot(i + (landing ? 1 : 0));
        if (q.y + 40 > h) break;
        const p = quilt[i];
        ctx.drawImage(p.img, q.x, q.y, p.img.width / dpr, p.img.height / dpr);
        ctx.fillStyle = "rgba(139, 147, 167, 0.6)";
        ctx.fillText(p.hash, q.x, q.y + p.img.height / dpr + 13);
      }
    }

    function land(c) {
      quilt.unshift({ c, img: swatch(c), hash: c.hash });
      if (quilt.length > 48) quilt.pop();
      tally.landed++;
    }

    function told() {
      tell("landed", tally.landed);
      tell("back", tally.back);
    }

    function frame(now) {
      if (!cur) { cur = pick(n++); cur.start = now; }
      let t = (now - cur.start) / 1000;
      if (skip) {
        skip = false;
        if (t < T.check) { cur.start -= (T.check - t) * 1000; t = T.check; }
      }
      if (t >= T.land) {
        land(cur);
        cur = pick(n++); cur.start = now; t = 0;
      }
      ctx.clearRect(0, 0, w, h);
      drawRail(t);
      drawQuilt(t >= T.check);
      drawChange(cur, t);
      told();
      raf = requestAnimationFrame(frame);
    }

    let raf = 0;
    const click = () => { skip = true; };
    const stop = () => {
      cancelAnimationFrame(raf);
      removeEventListener("resize", size);
      canvas.parentElement.removeEventListener("click", click);
    };
    size();
    addEventListener("resize", size);
    canvas.parentElement.addEventListener("click", click);

    if (still) {
      // No motion asked for: a quilt of what landed, and a change half woven.
      for (let i = 0; i < 9; i++) land(pick(n++));
      cur = pick(n++);
      const t = (T.gate + T.weave) / 2;
      drawRail(t);
      drawQuilt(false);
      drawChange(cur, t);
      told();
      return stop;
    }
    raf = requestAnimationFrame(frame);
    return stop;
  }

  (window.IFLOW_VIEWS = window.IFLOW_VIEWS || {}).loom = {
    label: "Loom",
    hint: "Each change is woven: its criteria are the weft, the units of its plan the warp. Click to hand it the next intent.",
    tally: [["landed", "landed"], ["back", "sent back and woven again"]],
    start,
  };
})();
