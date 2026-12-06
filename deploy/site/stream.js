// The path of changes, drawn as a stream. Each change is a handful of
// units — the dots — carried left to right through the six gates. A gate
// passes a unit, or holds it for a person (it sinks and waits, amber), or —
// at Assurance — sends it back to Execution with notes (violet), to be
// carried again. When every unit of a change is through, the change is a
// commit on main, which runs on to the right. A click is an intent: a
// change set off from where it was given.
(() => {
  "use strict";

  // start draws the stream on canvas, telling the tally through tell,
  // until the stop it returns is called.
  function start(canvas, tell) {
    const ctx = canvas.getContext("2d");
    const still = matchMedia("(prefers-reduced-motion: reduce)").matches;
    const SANS = "ui-sans-serif, -apple-system, system-ui, sans-serif";
    const MONO = "ui-monospace, SFMono-Regular, Menlo, monospace";

    const GATES = [
      { name: "Intent", pass: 0.995 },
      { name: "Work", pass: 0.985 },
      { name: "Admission", pass: 0.96 },
      { name: "Execution", pass: 0.97 },
      { name: "Assurance", pass: 0.9, back: true },
      { name: "Landing", pass: 0.99 },
    ];
    const INTENTS = [
      "make the greeting shoutable",
      "retry the upload on a dropped connection",
      "cache the rates for an hour",
      "drop the field nobody reads",
      "say why the import failed",
      "split the settings into sections",
      "keep the last ten runs",
      "stop an agent that stalls",
    ];
    const MAX = 700;
    const TICK = 1000 / 60;

    let w = 0, h = 0, dpr = 1, mid = 0;
    let gateX = [], landX = 0, mainX = 0;
    let dots = [];
    const changes = new Map(); // a change's id → how many of its units are still on the way
    let commits = [];        // on main: { x, hash, born }, oldest first
    const queued = [];       // commits made, waiting for room at the head of main
    let said = null;         // the intent last given: { text, x, y, at }
    const glow = GATES.map(() => ({ pass: 0, fail: 0 }));
    const tally = { landed: 0, held: 0, back: 0 };
    let next = 0;            // the next change's id

    function size() {
      dpr = Math.min(window.devicePixelRatio || 1, 2);
      const r = canvas.getBoundingClientRect();
      w = r.width; h = r.height; mid = h * 0.56;
      canvas.width = Math.round(w * dpr);
      canvas.height = Math.round(h * dpr);
      ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
      const left = w < 720 ? 0.08 : 0.4, right = w < 720 ? 0.7 : 0.78;
      gateX = GATES.map((_, i) => w * (left + (right - left) * i / (GATES.length - 1)));
      landX = gateX[gateX.length - 1];
      mainX = landX + 28;
    }

    // spread is how wide the stream is at x: wide where intents arrive,
    // narrowing to one line where they land.
    function spread(x) {
      const t = Math.min(Math.max((x - gateX[0]) / (landX - gateX[0]), 0), 1);
      return h * 0.32 * (1 - t) ** 1.5 + 1;
    }

    // change sets off a change of n units from x, y.
    function change(x, y, n) {
      const id = next++;
      let made = 0;
      const lane = Math.random() * 2 - 1;
      for (let i = 0; i < n && dots.length < MAX; i++, made++) {
        dots.push({
          id, x: x - Math.random() * 30, y: y + (Math.random() - 0.5) * 24,
          px: x, vx: 1.2 + Math.random() * 0.5, vy: (Math.random() - 0.5) * 0.6,
          lane: Math.max(-1, Math.min(1, lane + (Math.random() - 0.5) * 0.35)),
          seed: Math.random() * 1000, gate: 0, state: 0, age: 0, light: 0.3,
        });
      }
      if (made > 0) changes.set(id, { on: made });
    }

    // settle says a unit of change id reached main; a change all of whose
    // units have is a commit.
    function settle(id) {
      const c = changes.get(id);
      if (!c || --c.on > 0) return;
      changes.delete(id);
      const hash = (Math.imul(id + 7, 2654435761) >>> 0).toString(16).padStart(8, "0").slice(0, 7);
      queued.push(hash);
      tally.landed++;
    }

    function step(t) {
      for (const p of dots) {
        p.px = p.x; p.age++;
        if (p.state === 1) {
          // Held: it sinks to the shelf under the stream, and waits there
          // for a person; once they have answered, it goes on past the
          // gate that held it.
          p.vy += (mid + h * 0.32 + 18 - p.y) * 0.002;
          p.vy *= 0.92; p.vx *= 0.9;
          p.x += p.vx; p.y += p.vy;
          if (++p.held > 420) {
            p.state = ++p.gate === GATES.length ? 3 : 0;
            p.vx = 1; p.vy = -2.5;
            tally.held--;
          }
          continue;
        }
        if (p.state === 2) {
          // Sent back: an arc over the stream, to Execution again.
          const to = gateX[3] - 18;
          p.vx += (to - p.x) * 0.0016;
          p.vx *= 0.94;
          p.vy += (mid - h * 0.26 - p.y) * 0.002 + (p.x < to + 30 ? 0.12 : 0);
          p.vy *= 0.94;
          p.x += p.vx; p.y += p.vy;
          if (p.x < to + 8) { p.state = 0; p.gate = 3; p.vx = 1; }
          continue;
        }
        const field = Math.sin(p.x * 0.006 + t * 0.0004 + p.seed) * 0.04 +
          Math.sin(p.y * 0.01 - t * 0.0003) * 0.025;
        const to = p.state === 3 ? mid : mid + p.lane * spread(p.x);
        p.vy += field + (to - p.y) * (p.state === 3 ? 0.02 : 0.0025);
        p.vy *= p.state === 3 ? 0.8 : 0.95;
        p.vx += ((p.state === 3 ? 2.2 : 1.6) - p.vx) * 0.05;
        p.x += p.vx; p.y += p.vy;

        if (p.gate < GATES.length && p.px < gateX[p.gate] && p.x >= gateX[p.gate]) {
          const g = GATES[p.gate];
          if (Math.random() < g.pass) {
            glow[p.gate].pass = 1;
            p.light = Math.min(1, p.light + 0.12);
            if (++p.gate === GATES.length) p.state = 3;
          } else if (g.back) {
            glow[p.gate].fail = 1;
            p.state = 2; p.vx = -1.5; p.vy = -1.2;
            tally.back++;
          } else {
            glow[p.gate].fail = 1;
            p.state = 1; p.held = 0;
            tally.held++;
          }
        }
      }
      // What reached main is through.
      dots = dots.filter((p) => {
        if (p.state === 3 && p.x >= mainX) { settle(p.id); return false; }
        return true;
      });
      // Main runs on: its commits move right, and leave at its end; a
      // commit made waits until the one before it has moved on.
      for (const c of commits) { c.x += 0.32; c.born *= 0.993; }
      const last = commits[commits.length - 1];
      if (queued.length && (!last || last.x - mainX >= 28)) commits.push({ x: mainX, hash: queued.shift(), born: 1 });
      commits = commits.filter((c) => c.x < w - 20);
    }

    function draw(t) {
      ctx.clearRect(0, 0, w, h);

      // The gates.
      ctx.font = `12px ${SANS}`;
      ctx.textAlign = "center";
      const base = mid + h * 0.32 + 46;
      for (let i = 0; i < GATES.length; i++) {
        const x = gateX[i], g = glow[i];
        const top = mid - spread(x) - 36, bottom = mid + spread(x) + 36;
        ctx.strokeStyle = g.fail > g.pass ? `rgba(255, 181, 71, ${0.12 + g.fail * 0.45})` : `rgba(127, 227, 255, ${0.1 + g.pass * 0.3})`;
        ctx.lineWidth = 1;
        ctx.setLineDash([3, 6]);
        ctx.beginPath(); ctx.moveTo(x, top); ctx.lineTo(x, bottom); ctx.stroke();
        ctx.setLineDash([]);
        ctx.fillStyle = `rgba(139, 147, 167, ${0.75 + g.pass * 0.25})`;
        ctx.fillText(String(i + 1), x, base);
        ctx.fillStyle = "rgba(232, 236, 244, 0.8)";
        ctx.fillText(GATES[i].name, x, base + 16);
        g.pass *= 0.94; g.fail *= 0.96;
      }

      // Main: the line every change lands on, its commits on it.
      ctx.strokeStyle = "rgba(143, 240, 176, 0.45)";
      ctx.lineWidth = 1.5;
      ctx.beginPath(); ctx.moveTo(mainX, mid); ctx.lineTo(w - 12, mid); ctx.stroke();
      ctx.font = `11px ${MONO}`;
      ctx.textAlign = "left";
      ctx.fillStyle = "rgba(143, 240, 176, 0.85)";
      ctx.textAlign = "right";
      ctx.fillText("main →", w - 12, mid - 10);
      ctx.textAlign = "left";
      for (let i = 0; i < commits.length; i++) {
        const c = commits[i], fade = Math.min(1, (w - 20 - c.x) / 60);
        ctx.globalAlpha = fade;
        const r = 4 + Math.max(0, c.born - 0.7) * 12;
        ctx.fillStyle = "#07090e";
        ctx.strokeStyle = `rgba(143, 240, 176, ${0.7 + c.born * 0.3})`;
        ctx.lineWidth = 1.6;
        ctx.beginPath(); ctx.arc(c.x, mid, r, 0, Math.PI * 2); ctx.fill(); ctx.stroke();
        // Its hash, for a while after it is made.
        if (c.born > 0.12) {
          ctx.textAlign = "center";
          ctx.fillStyle = `rgba(139, 147, 167, ${Math.min(1, c.born * 1.4)})`;
          ctx.fillText(c.hash, c.x, mid + (i % 2 ? -14 : 22));
          ctx.textAlign = "left";
        }
        ctx.globalAlpha = 1;
      }

      // The units.
      for (const p of dots) {
        let c, r = 2;
        if (p.state === 1) { c = `rgba(255, 181, 71, ${0.6 + 0.35 * Math.sin(t * 0.004 + p.seed)})`; r = 2.4; }
        else if (p.state === 2) c = "rgba(197, 155, 255, 0.95)";
        else if (p.state === 3) { c = "rgba(190, 250, 210, 0.95)"; r = 2.2; }
        else c = `rgba(${127 + p.light * 128 | 0}, ${227 + p.light * 28 | 0}, 255, ${0.45 + p.light * 0.5})`;
        ctx.fillStyle = c;
        ctx.beginPath(); ctx.arc(p.x, p.y, r, 0, Math.PI * 2); ctx.fill();
      }

      // The intent last given, for a moment where it was given.
      if (said) {
        const a = 1 - (t - said.at) / 1800;
        if (a <= 0) said = null;
        else {
          ctx.globalAlpha = Math.min(1, a * 2);
          ctx.font = `13px ${SANS}`;
          ctx.fillStyle = "#e8ecf4";
          ctx.fillText("“" + said.text + "”", said.x + 14, said.y + 4);
          ctx.globalAlpha = 1;
        }
      }
    }

    function told() {
      tell("landed", tally.landed);
      tell("held", tally.held);
      tell("back", tally.back);
    }

    // The stream moves by the clock, in ticks of a sixtieth of a second,
    // however often the screen draws.
    let raf = 0, clock = -1, trickle = 0;
    function frame(now) {
      if (clock < 0) clock = now;
      let ticks = Math.min(Math.floor((now - clock) / TICK), 6);
      clock = ticks === 6 ? now : clock + ticks * TICK;
      while (ticks-- > 0) {
        trickle += TICK;
        if (trickle > 520) {
          trickle = 0;
          change(-10, mid + (Math.random() - 0.5) * h * 0.56, 6 + (Math.random() * 7 | 0));
        }
        step(now);
      }
      draw(now);
      told();
      raf = requestAnimationFrame(frame);
    }

    const click = (e) => {
      const r = canvas.getBoundingClientRect();
      const x = e.clientX - r.left, y = e.clientY - r.top;
      said = { text: INTENTS[Math.random() * INTENTS.length | 0], x, y, at: performance.now() };
      change(Math.min(x, gateX[0] - 10), y, 10);
    };
    const stop = () => {
      cancelAnimationFrame(raf);
      removeEventListener("resize", size);
      canvas.parentElement.removeEventListener("click", click);
    };
    size();
    addEventListener("resize", size);
    canvas.parentElement.addEventListener("click", click);

    if (still) {
      // No motion asked for: the stream as it stands after a while, still.
      for (let t = 0; t < 40000; t += TICK) {
        if (Math.random() < 0.032) change(-10, mid + (Math.random() - 0.5) * h * 0.56, 7);
        step(t);
      }
      draw(40000);
      told();
      return stop;
    }
    raf = requestAnimationFrame(frame);
    return stop;
  }

  (window.IFLOW_VIEWS = window.IFLOW_VIEWS || {}).stream = {
    label: "Stream",
    hint: "Each dot is a unit of a change; a gate passes it, holds it for you, or sends it back. A change whose units are all through is a commit on main. Click to hand it an intent.",
    tally: [["landed", "landed"], ["held", "held for you"], ["back", "sent back"]],
    start,
  };
})();
