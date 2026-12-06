// The path of a change, drawn as a stream: each particle is a piece of
// work, carried left to right through the six gates. A gate passes it, or
// holds it for a person (it sinks and waits, amber), or — at Assurance —
// sends it back to Execution with notes (violet), to be carried again.
// What passes every gate joins the one bright line of what landed.
// A click is an intent: a bundle of work starts where it was given.
(() => {
  "use strict";

  const canvas = document.getElementById("flow");
  const ctx = canvas.getContext("2d", { alpha: false });
  const out = {
    landed: document.getElementById("landed"),
    held: document.getElementById("held"),
    back: document.getElementById("back"),
    spent: document.getElementById("spent"),
    said: document.getElementById("said"),
  };
  const still = matchMedia("(prefers-reduced-motion: reduce)").matches;

  const GATES = [
    { name: "Intent", pass: 0.995 },
    { name: "Work", pass: 0.985 },
    { name: "Admission", pass: 0.95 },
    { name: "Execution", pass: 0.97 },
    { name: "Assurance", pass: 0.82, back: true },
    { name: "Landing", pass: 0.985 },
  ];
  const INTENTS = [
    "make the greeting shoutable",
    "retry the upload on a dropped connection",
    "cache the rates for an hour",
    "drop the field nobody reads",
    "say why the import failed",
    "split the settings into sections",
    "keep the last ten runs",
    "time out a stalled agent",
  ];
  const MAX = 900;
  const INK = "#07090e";

  let w = 0, h = 0, dpr = 1;
  let parts = [];
  let gateX = [];
  let glow = GATES.map(() => ({ pass: 0, fail: 0 }));
  let landX = 0, endX = 0;
  let tally = { landed: 0, held: 0, back: 0, spent: 0 };
  let saidTimer = 0;

  function size() {
    dpr = Math.min(window.devicePixelRatio || 1, 2);
    const r = canvas.getBoundingClientRect();
    w = r.width; h = r.height;
    canvas.width = Math.round(w * dpr);
    canvas.height = Math.round(h * dpr);
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    const left = w < 720 ? 0.1 : 0.42, right = 0.86;
    gateX = GATES.map((_, i) => w * (left + (right - left) * i / (GATES.length - 1)));
    landX = gateX[gateX.length - 1];
    endX = w * 0.97;
    ctx.fillStyle = INK;
    ctx.fillRect(0, 0, w, h);
  }

  // spread is how wide the stream is at x: wide where intents arrive,
  // narrowing to one line where they land.
  function spread(x) {
    const t = Math.min(Math.max((x - gateX[0]) / (landX - gateX[0]), 0), 1);
    return h * 0.34 * (1 - t) ** 1.6 + 2;
  }

  function spawn(x, y, n) {
    for (let i = 0; i < n && parts.length < MAX; i++) {
      parts.push({
        x: x + Math.random() * 12,
        y: y + (Math.random() - 0.5) * 28,
        px: x, py: y,
        vx: 0.7 + Math.random() * 0.5,
        vy: (Math.random() - 0.5) * 0.8,
        lane: Math.random() * 2 - 1,
        seed: Math.random() * 1000,
        gate: 0,      // the next gate to cross
        state: 0,     // 0 carried, 1 held, 2 sent back, 3 landing
        age: 0,
        light: 0.35,
      });
    }
  }

  function step(t) {
    const mid = h * 0.56;
    for (const p of parts) {
      p.px = p.x; p.py = p.y; p.age++;
      if (p.state === 1) {
        // Held: it sinks to the shelf under the stream and waits there for
        // a person.
        p.vy += (mid + h * 0.34 + 18 - p.y) * 0.002;
        p.vy *= 0.92; p.vx *= 0.9;
        p.x += p.vx; p.y += p.vy;
        continue;
      }
      if (p.state === 2) {
        // Sent back: an arc over the stream, to Execution again.
        const target = gateX[3] - 18;
        p.vx += (target - p.x) * 0.0016;
        p.vx *= 0.94;
        p.vy += (mid - h * 0.28 - p.y) * 0.002 + (p.x < target + 30 ? 0.12 : 0);
        p.vy *= 0.94;
        p.x += p.vx; p.y += p.vy;
        if (p.x < target + 8) { p.state = 0; p.gate = 3; p.vx = 0.8; }
        continue;
      }
      const field = Math.sin(p.x * 0.006 + t * 0.0004 + p.seed) * 0.05 +
        Math.sin(p.y * 0.01 - t * 0.0003) * 0.03;
      const target = mid + p.lane * spread(p.x);
      p.vy += field + (target - p.y) * 0.0025;
      p.vy *= 0.95;
      const fast = p.state === 3 ? 2.4 : 1;
      p.vx += (1.6 * fast - p.vx) * 0.05;
      p.x += p.vx; p.y += p.vy;

      if (p.gate < GATES.length && p.px < gateX[p.gate] && p.x >= gateX[p.gate]) {
        const g = GATES[p.gate];
        tally.spent += 0.0007 + Math.random() * 0.0006;
        if (Math.random() < g.pass) {
          glow[p.gate].pass = 1;
          p.light = Math.min(1, p.light + 0.12);
          p.gate++;
          if (p.gate === GATES.length) p.state = 3;
        } else if (g.back) {
          glow[p.gate].fail = 1;
          p.state = 2; p.vx = -1.5; p.vy = -1.2;
          tally.back++;
        } else {
          glow[p.gate].fail = 1;
          p.state = 1;
          tally.held++;
        }
      }
    }
    // What reached the end landed; what was held a long while is let go,
    // as a person would answer it.
    parts = parts.filter((p) => {
      if (p.x > endX) { tally.landed++; return false; }
      if (p.state === 1 && p.age > 1400) { tally.held = Math.max(0, tally.held - 1); return false; }
      return p.x > -20;
    });
  }

  function draw(t) {
    // A fading veil, not a clear: the stream leaves trails.
    ctx.fillStyle = "rgba(7, 9, 14, 0.16)";
    ctx.fillRect(0, 0, w, h);

    // The gates.
    ctx.font = "12px ui-sans-serif, -apple-system, system-ui, sans-serif";
    ctx.textAlign = "center";
    for (let i = 0; i < GATES.length; i++) {
      const x = gateX[i], g = glow[i];
      const top = h * 0.56 - spread(x) - 40, bottom = h * 0.56 + spread(x) + 40;
      const base = h * 0.56 + h * 0.34 + 46;
      ctx.strokeStyle = `rgba(127, 227, 255, ${0.07 + g.pass * 0.25})`;
      if (g.fail > g.pass) ctx.strokeStyle = `rgba(255, 181, 71, ${0.1 + g.fail * 0.4})`;
      ctx.lineWidth = 1;
      ctx.setLineDash([3, 6]);
      ctx.beginPath(); ctx.moveTo(x, top); ctx.lineTo(x, bottom); ctx.stroke();
      ctx.setLineDash([]);
      ctx.fillStyle = "rgba(7, 9, 14, 0.9)";
      ctx.fillRect(x - 46, base - 12, 92, 34);
      ctx.fillStyle = `rgba(139, 147, 167, ${0.75 + g.pass * 0.25})`;
      ctx.fillText(String(i + 1), x, base);
      ctx.fillStyle = "rgba(232, 236, 244, 0.8)";
      ctx.fillText(GATES[i].name, x, base + 16);
      g.pass *= 0.94; g.fail *= 0.96;
    }

    // The work.
    ctx.lineCap = "round";
    for (const p of parts) {
      let c;
      if (p.state === 1) c = `rgba(255, 181, 71, ${0.55 + 0.35 * Math.sin(t * 0.004 + p.seed)})`;
      else if (p.state === 2) c = "rgba(197, 155, 255, 0.9)";
      else if (p.state === 3) c = "rgba(200, 255, 220, 0.95)";
      else c = `rgba(${127 + p.light * 128 | 0}, ${227 + p.light * 28 | 0}, 255, ${0.35 + p.light * 0.5})`;
      if (p.state === 1) {
        // Waiting stands still: a point that breathes, not a stroke.
        ctx.fillStyle = c;
        ctx.beginPath(); ctx.arc(p.x, p.y, 2.2, 0, Math.PI * 2); ctx.fill();
        continue;
      }
      ctx.strokeStyle = c;
      ctx.lineWidth = p.state === 3 ? 2.2 : 1.6;
      ctx.beginPath(); ctx.moveTo(p.px, p.py); ctx.lineTo(p.x, p.y); ctx.stroke();
    }

    // Where it lands.
    const pulse = 0.5 + 0.5 * Math.sin(t * 0.003);
    const grad = ctx.createRadialGradient(endX, h * 0.56, 0, endX, h * 0.56, 26 + pulse * 8);
    grad.addColorStop(0, "rgba(143, 240, 176, 0.5)");
    grad.addColorStop(1, "rgba(143, 240, 176, 0)");
    ctx.fillStyle = grad;
    ctx.fillRect(endX - 40, h * 0.56 - 40, 80, 80);
  }

  function tell() {
    out.landed.textContent = tally.landed;
    out.held.textContent = tally.held;
    out.back.textContent = tally.back;
    out.spent.textContent = "$" + tally.spent.toFixed(2);
  }

  // An intent given where the person clicked: its words shown for a
  // moment, and its work set off from there.
  function give(x, y) {
    const words = INTENTS[Math.random() * INTENTS.length | 0];
    out.said.textContent = "“" + words + "”";
    out.said.style.left = x + "px";
    out.said.style.top = y + "px";
    out.said.classList.add("on");
    clearTimeout(saidTimer);
    saidTimer = setTimeout(() => out.said.classList.remove("on"), 1600);
    spawn(Math.min(x, gateX[0] - 10), y, 36);
  }

  // The stream moves by the clock, in ticks of a sixtieth of a second,
  // however often the screen draws: as fast on a slow screen as on a quick
  // one, and a hidden page, which draws seldom, catches up a little at most.
  const TICK = 1000 / 60;
  let last = 0, clock = -1, trickle = 0;
  function frame(t) {
    if (clock < 0) clock = t;
    let ticks = Math.min(Math.floor((t - clock) / TICK), 6);
    clock = ticks === 6 ? t : clock + ticks * TICK;
    while (ticks-- > 0) {
      trickle += TICK;
      if (trickle > 70) {
        trickle = 0;
        spawn(-10, h * 0.56 + (Math.random() - 0.5) * h * 0.6, 1);
      }
      step(t);
    }
    draw(t);
    if (t - last > 200) { last = t; tell(); }
    requestAnimationFrame(frame);
  }

  size();
  addEventListener("resize", size);
  canvas.parentElement.addEventListener("click", (e) => {
    const r = canvas.getBoundingClientRect();
    give(e.clientX - r.left, e.clientY - r.top);
  });

  if (still) {
    // No motion asked for: the stream as it stands after a while, still.
    for (let i = 0; i < 260; i++) spawn(-10, h * 0.56 + (Math.random() - 0.5) * h * 0.6, 1);
    for (let t = 0; t < 30000; t += TICK) {
      step(t);
      if (Math.random() < 0.15) spawn(-10, h * 0.56 + (Math.random() - 0.5) * h * 0.6, 1);
      if (t > 27000) draw(t); // the last seconds, so that it has its trails
    }
    tell();
    return;
  }
  requestAnimationFrame(frame);
})();
