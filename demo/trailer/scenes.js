// SPDX-License-Identifier: GPL-3.0-or-later
// Orbit trailer: 1920×1080 motion graphics drawn by render(t) (seconds). Deterministic: no CSS animations or timers,
// so render.mjs can step it frame by frame. Globals from render.mjs: I (lucide icons), IMG (data URIs).

const W = 1920, H = 1080;
const DURATION = 56;
const clamp = (x, a = 0, b = 1) => Math.min(b, Math.max(a, x));
const lerp = (a, b, p) => a + (b - a) * p;
const ease = {
  out: t => 1 - Math.pow(1 - t, 3),
  io: t => (t < 0.5 ? 4 * t * t * t : 1 - Math.pow(-2 * t + 2, 3) / 2),
  back: t => { const c1 = 1.70158, c3 = c1 + 1; return 1 + c3 * Math.pow(t - 1, 3) + c1 * Math.pow(t - 1, 2); },
  lin: t => t,
};
// progress of a tween that starts at a and lasts d
const p = (t, a, d, e = ease.out) => e(clamp((t - a) / d));
const el = html => { const d = document.createElement('div'); d.innerHTML = html.trim(); return d.firstElementChild; };
const ic = (n, s = 24, sw = 2) => `<svg viewBox="0 0 24 24" width="${s}" height="${s}" fill="none" stroke="currentColor" stroke-width="${sw}" stroke-linecap="round" stroke-linejoin="round">${I[n] || ''}</svg>`;
function put(e, { x = 0, y = 0, s = 1, r = 0, o = 1, sx, sy } = {}) {
  e.style.transform = `translate(${x}px,${y}px) rotate(${r}deg) scale(${sx ?? s},${sy ?? s})`;
  e.style.opacity = o;
}
// pseudo-random, stable per seed
const rnd = n => { const x = Math.sin(n * 127.1 + 311.7) * 43758.5453; return x - Math.floor(x); };

const stage = document.getElementById('stage');
// centre of an element in stage pixels (dx/dy: offset from centre)
const at = (e, dx = 0, dy = 0) => { const r = e.getBoundingClientRect(); return [r.left + r.width / 2 + dx, r.top + r.height / 2 + dy]; };

// ---------- shared pieces ----------

// A headline block: kicker + title words that rise in one by one, and an optional subline.
function headline(root, { kicker, title, sub, y = 72, isNew = false }) {
  const h = el(`<div class="head" style="top:${y}px">
    <div class="kick${isNew ? ' new' : ''}">${isNew ? '<b>NEW</b>' : ''}${kicker}</div>
    <h1>${title.split(' ').map(w => `<span class="w">${w}</span>`).join(' ')}</h1>
    ${sub ? `<p class="sub">${sub}</p>` : ''}</div>`);
  root.appendChild(h);
  const words = [...h.querySelectorAll('.w')], k = h.querySelector('.kick'), s = h.querySelector('.sub');
  return (t, subAt = 1.1) => {
    put(k, { y: lerp(16, 0, p(t, 0.05, 0.5)), o: p(t, 0.05, 0.5) });
    words.forEach((w, i) => { const q = p(t, 0.15 + i * 0.06, 0.55); put(w, { y: lerp(46, 0, q), o: q }); });
    if (s) { const q = p(t, subAt, 0.6); put(s, { y: lerp(14, 0, q), o: q }); }
  };
}

// A tap: expanding ring + dot at (x, y) of root, starting at time a.
function tapper(root) {
  const e = el('<div class="tap"><i></i><b></b></div>');
  root.appendChild(e);
  return (t, a, x, y) => {
    const q = clamp((t - a) / 0.6);
    const on = t >= a - 0.25 && t <= a + 0.6;
    e.style.left = `${x}px`; e.style.top = `${y}px`;
    e.style.opacity = on ? 1 : 0;
    const pre = p(t, a - 0.25, 0.25);
    put(e.querySelector('b'), { s: t < a ? lerp(1.6, 1, pre) : lerp(1, 0.6, q), o: t < a ? pre : 1 - q });
    put(e.querySelector('i'), { s: lerp(0.2, 2.4, ease.out(q)), o: t < a ? 0 : (1 - q) * 0.9 });
  };
}

// Code editor window (also used as "the other PC's desktop").
function editor(lines, { title = 'server.ts — orbit', w = 640, h = 380, palette = false } = {}) {
  const code = lines.map((l, i) => `<div class="ln"><span class="no">${i + 1}</span>${l}</div>`).join('');
  return `<div class="ed" style="width:${w}px;height:${h}px">
    <div class="ed-top"><i></i><i></i><i></i><span>${title}</span></div>
    <div class="ed-body"><div class="ed-side">${['files', 'search', 'git', 'play'].map(() => '<u></u>').join('')}</div>
    <div class="ed-code">${code}</div></div>
    ${palette ? `<div class="ed-pal"><div class="ed-pal-in">&gt; <span class="pal-txt"></span><i class="caret"></i></div>
      <div class="ed-pal-row on">Format Document <em>Shift+Alt+F</em></div><div class="ed-pal-row">Format Selection</div></div>` : ''}
  </div>`;
}
const K = s => `<span class="k">${s}</span>`, S = s => `<span class="s">${s}</span>`, F = s => `<span class="f">${s}</span>`, C = s => `<span class="c">${s}</span>`;
const CODE = [
  `${K('import')} { serve } ${K('from')} ${S("'orbit/http'")}`,
  '',
  `${K('export async function')} ${F('upload')}(file) {`,
  `  ${K('const')} res = ${K('await')} ${F('fetch')}(${S("'/api/files'")}, {`,
  `    method: ${S("'POST'")}, body: file,`,
  '  })',
  `  ${C('// TODO: retry with backoff')}`,
  `  ${K('return')} res.${F('json')}()`,
  '}',
  '',
  `${F('serve')}({ port: ${S('5173')} })`,
];

function monitor(content, w = 640, h = 400) {
  return `<div class="mon" style="width:${w + 24}px"><div class="mon-scr" style="width:${w}px;height:${h}px">${content}</div><div class="mon-neck"></div><div class="mon-foot"></div></div>`;
}

function deviceIcon(name, size = 56) {
  return `<div class="dic" style="width:${size}px;height:${size}px">${ic(name, size * 0.46)}</div>`;
}

// ---------- scenes ----------
const scenes = [];
function scene(a, b, build) {
  const root = el('<div class="scene"></div>');
  stage.appendChild(root);
  const draw = build(root, b - a);
  scenes.push({ a, b, root, draw });
}

// 1 — intro: logo, orbits, devices circling in
scene(0, 5.2, root => {
  const rings = [230, 350, 470].map(r => { const e = el(`<div class="ring" style="width:${r * 2}px;height:${r * 2}px;left:${960 - r}px;top:${470 - r}px"></div>`); root.appendChild(e); return e; });
  const logo = el(`<div class="logo" style="left:${960 - 80}px;top:${470 - 80}px">${ic('orbit', 92, 1.6)}</div>`);
  root.appendChild(logo);
  const devs = ['pc', 'laptop', 'phone', 'watch', 'headphones'].map((n, i) => { const e = el(`<div class="orb-dev">${ic(n, 30)}</div>`); root.appendChild(e); return { e, i }; });
  const title = el('<div class="intro-t"><h1><span>All your devices.</span> <span>One remote.</span></h1><p>Windows PCs · Android phones · Wear OS · earbuds — over your own Tailscale network</p></div>');
  root.appendChild(title);
  const [l1, l2] = title.querySelectorAll('span'), sub = title.querySelector('p');
  return t => {
    rings.forEach((r, i) => put(r, { s: lerp(0.5, 1, p(t, 0.1 + i * 0.12, 1.2)), o: p(t, 0.1 + i * 0.12, 1.0) * (0.9 - i * 0.2) }));
    put(logo, { s: lerp(0, 1, p(t, 0.15, 0.8, ease.back)), r: lerp(-120, 0, p(t, 0.15, 1.1)), o: p(t, 0.15, 0.3) });
    devs.forEach(({ e, i }) => {
      const R = [350, 470, 350, 230, 470][i], a0 = ([-90, 30, 140, 230, 200][i]) * Math.PI / 180 + t * 0.3;
      const q = p(t, 0.6 + i * 0.12, 0.9, ease.back);
      const rr = lerp(R * 1.8, R, p(t, 0.6 + i * 0.12, 1.1));
      e.style.left = `${960 + Math.cos(a0) * rr - 34}px`;
      e.style.top = `${470 + Math.sin(a0) * rr * 0.62 - 34}px`;
      put(e, { s: q, o: clamp(q) });
    });
    put(l1, { y: lerp(40, 0, p(t, 1.6, 0.7)), o: p(t, 1.6, 0.7) });
    put(l2, { y: lerp(40, 0, p(t, 1.95, 0.7)), o: p(t, 1.95, 0.7) });
    put(sub, { y: lerp(12, 0, p(t, 2.6, 0.7)), o: p(t, 2.6, 0.7) * 0.9 });
  };
});

// 2 — one tap locks the laptop; shutdown with Undo
scene(5.2, 12.2, root => {
  const head = headline(root, { kicker: 'Power', title: 'One tap. Any PC.', sub: 'Lock · Sleep · Shut down · Restart · Wake-on-LAN — from your phone, watch or another PC.' });
  const phone = el(`<div class="phone" style="left:300px;top:300px;width:315px;height:700px"><img src="${IMG.home}"></div>`);
  root.appendChild(phone);
  const lap = el(`<div class="lap" style="left:900px;top:330px"><div class="lap-scr">
      <div class="desk">${editor(CODE.slice(0, 9), { w: 520, h: 300, title: 'upload.ts' })}</div>
      <div class="lockscr"><div class="lk-time">12:00</div><div class="lk-ic">${ic('lock', 46)}</div><div class="lk-n">Laptop is locked</div></div>
    </div><div class="lap-base"></div></div>`);
  root.appendChild(lap);
  const beam = el(`<svg class="beam" width="${W}" height="${H}"><path d="M 560 560 C 700 360, 820 360, 980 470" /><circle r="7"/></svg>`);
  root.appendChild(beam);
  const path = beam.querySelector('path'), dot = beam.querySelector('circle'), len = path.getTotalLength();
  path.style.strokeDasharray = `${len}`;
  const ok = el(`<div class="pill okp" style="left:1110px;top:830px">${ic('check', 20, 2.6)}Laptop locked</div>`);
  root.appendChild(ok);
  const undo = el(`<div class="undo" style="left:1000px;top:900px"><svg width="40" height="40" viewBox="0 0 40 40"><circle cx="20" cy="20" r="16" class="u-bg"/><circle cx="20" cy="20" r="16" class="u-fg"/></svg>
    <span class="u-txt">Shutting down Desk PC in <b class="u-n">10</b> s</span><span class="u-btn">${ic('undo', 18)}Undo</span></div>`);
  root.appendChild(undo);
  const ufg = undo.querySelector('.u-fg'), un = undo.querySelector('.u-n'), utxt = undo.querySelector('.u-txt'), ubtn = undo.querySelector('.u-btn');
  const tap = tapper(root);
  return t => {
    head(t, 4.2);
    put(phone, { y: lerp(260, 0, p(t, 0.2, 0.8)), o: p(t, 0.2, 0.5) });
    put(lap, { x: lerp(160, 0, p(t, 0.45, 0.8)), o: p(t, 0.45, 0.6) });
    tap(t, 1.5, 300 + 315 * 0.185, 300 + 700 * 0.345);
    const b = p(t, 1.6, 0.6, ease.io);
    path.style.strokeDashoffset = `${len * (1 - b)}`;
    beam.style.opacity = t < 2.6 ? 1 : 1 - p(t, 2.6, 0.4);
    const pt = path.getPointAtLength(len * b);
    dot.setAttribute('cx', pt.x); dot.setAttribute('cy', pt.y); dot.style.opacity = b > 0 && b < 1 ? 1 : 0;
    const lk = lap.querySelector('.lockscr');
    put(lk, { o: p(t, 2.2, 0.35), s: lerp(1.06, 1, p(t, 2.2, 0.5)) });
    put(ok, { s: p(t, 2.45, 0.5, ease.back), o: p(t, 2.45, 0.2) * (1 - p(t, 3.9, 0.3)) });
    // shutdown countdown with Undo
    const uq = p(t, 4.1, 0.5, ease.back);
    put(undo, { y: lerp(40, 0, uq), o: clamp(uq) });
    const cd = clamp((t - 4.3) / 10);
    ufg.style.strokeDashoffset = `${100.5 * cd}`;
    un.textContent = Math.max(1, Math.ceil(10 - (t - 4.3)));
    if (t < 5.75) tap(t, 5.6, ...at(ubtn)); else tap(t, 5.6, 0, 0);
    if (t > 5.75) { utxt.innerHTML = 'Cancelled — nothing happened'; ubtn.style.opacity = 0; undo.classList.add('done'); }
    else { utxt.innerHTML = `Shutting down Desk PC in <b class="u-n">${Math.max(1, Math.ceil(10 - (t - 4.3)))}</b> s`; ubtn.style.opacity = 1; undo.classList.remove('done'); }
  };
});

// 3 — every device at a glance
scene(12.2, 18.2, root => {
  const head = headline(root, { kicker: 'Status', title: 'Every battery. Every device.', sub: 'Battery, network and last-seen for PCs, phones, watch and earbuds — live, at a glance.' });
  const data = [
    ['pc', 'Desk PC', 'Ethernet · 6 ms', null],
    ['laptop', 'Laptop', 'Wi-Fi · Home', 64, true],
    ['phone', 'Galaxy S24', 'Wi-Fi · Home-5G', 92],
    ['watch', 'Galaxy Watch', 'Bluetooth', 58],
    ['headphones', 'Buds', 'Bluetooth', 18],
  ];
  const cards = data.map(([icon, name, net, bat, chg], i) => {
    const c = el(`<div class="card" style="left:${148 + i * 332}px;top:400px">
      <div class="c-top">${deviceIcon(icon, 52)}<span class="dot"></span></div>
      <div class="c-name">${name}</div><div class="c-net">${ic(net.startsWith('Eth') ? 'link' : net.startsWith('Blue') ? 'bluetooth' : 'wifi', 16)}${net}</div>
      <div class="c-bat"><b class="c-n">${bat == null ? 'AC' : '0'}</b>${bat == null ? ic('plug', 22) : '<small>%</small>'}${chg ? `<span class="bolt">${ic('battery_charging', 22)}</span>` : ''}</div>
      <div class="c-bar"><i></i></div></div>`);
    root.appendChild(c);
    return { c, bat, n: c.querySelector('.c-n'), bar: c.querySelector('.c-bar i'), i };
  });
  const alert = el(`<div class="pill warnp" style="left:1490px;top:700px">${ic('bell', 18)}Buds 18% — charge soon</div>`);
  root.appendChild(alert);
  return t => {
    head(t);
    cards.forEach(({ c, bat, n, bar, i }) => {
      const q = p(t, 0.5 + i * 0.12, 0.8, ease.back);
      put(c, { y: lerp(120, 0, q), o: clamp(p(t, 0.5 + i * 0.12, 0.4)) });
      if (bat != null) {
        const v = Math.round(bat * p(t, 0.9 + i * 0.12, 1.2));
        n.textContent = v;
        bar.style.width = `${v}%`;
        bar.style.background = bat < 20 ? 'var(--warn)' : 'var(--ok)';
      } else bar.style.width = `${100 * p(t, 0.9, 1.2)}%`;
    });
    put(alert, { s: p(t, 3.3, 0.5, ease.back), o: p(t, 3.3, 0.25) });
  };
});

// 4 — find my phone from the watch
scene(18.2, 24.2, root => {
  const head = headline(root, { kicker: 'Find', title: 'Lost your phone? Ring it from your wrist.', sub: 'Ring any device — PC, laptop, phone, watch, earbuds. Last-seen location and left-behind alerts.' });
  const watch = el(`<div class="watch" style="left:420px;top:390px"><div class="w-face">
      <div class="w-time">11:26</div><div class="w-btn">${ic('phone', 34)}<span>Find phone</span></div></div></div>`);
  root.appendChild(watch);
  const ph = el(`<div class="phone ph-ring" style="left:1240px;top:330px;width:300px;height:620px"><div class="ring-ui">
      ${ic('ring', 96, 1.6)}<b>Ringing</b><span>from Galaxy Watch</span><div class="r-stop">Stop</div></div></div>`);
  const waves = [0, 1, 2].map(() => { const e = el('<div class="wave"></div>'); root.appendChild(e); return e; });
  root.appendChild(ph);
  const beam = el(`<svg class="beam" width="${W}" height="${H}"><path d="M 720 560 C 900 420, 1080 420, 1240 560" /></svg>`);
  root.appendChild(beam);
  const path = beam.querySelector('path'), len = path.getTotalLength();
  path.style.strokeDasharray = `${len}`;
  const tap = tapper(root);
  return t => {
    head(t, 4.0);
    put(watch, { s: lerp(0.7, 1, p(t, 0.3, 0.8, ease.back)), o: p(t, 0.3, 0.4) });
    put(ph, { y: lerp(200, 0, p(t, 0.5, 0.8)), o: p(t, 0.5, 0.5), r: t > 2.0 ? Math.sin((t - 2) * 38) * 4 * (t < 5.6 ? 1 : 0) : 0 });
    tap(t, 1.4, 420 + 170, 390 + 225);
    path.style.strokeDashoffset = `${len * (1 - p(t, 1.5, 0.5, ease.io))}`;
    beam.style.opacity = 1 - p(t, 2.3, 0.4);
    ph.classList.toggle('lit', t > 2.0);
    waves.forEach((w, i) => {
      const ph0 = ((t - 2.0) / 1.4 + i / 3) % 1, on = t > 2.0;
      w.style.left = `${1390 - 160}px`; w.style.top = `${640 - 160}px`;
      put(w, { s: lerp(0.6, 2.3, ph0), o: on ? (1 - ph0) * 0.55 : 0 });
    });
  };
});

// 5 — clipboard + files
scene(24.2, 30.2, root => {
  const head = headline(root, { kicker: 'Clipboard & files', title: 'Copy here. Paste there.', sub: 'Clipboard syncs by itself. Links and files go both ways — drop a file on a device card.' });
  const lines = CODE.slice();
  lines[10] = `<span class="sel">${F('serve')}({ port: ${S('5173')} })</span>`;
  const mon = el(`<div class="abs" style="left:170px;top:300px">${monitor(editor(lines, { w: 700, h: 440 }), 700, 440)}</div>`);
  root.appendChild(mon);
  const keys = el(`<div class="keys" style="left:430px;top:820px">${'<span class="key">Ctrl</span><span class="plus">+</span><span class="key">C</span>'}</div>`);
  root.appendChild(keys);
  const ph = el(`<div class="phone" style="left:1350px;top:300px;width:310px;height:660px"><div class="ph-ui">
      <div class="ph-note">${ic('clipboard', 20)}<div><b>Copied from Desk PC</b><span>serve({ port: 5173 })</span></div></div>
      <div class="ph-gal">${[0, 1, 2, 3, 4, 5].map(i => `<i style="background:hsl(${200 + i * 25} 35% ${30 + (i % 3) * 8}%)"></i>`).join('')}</div>
    </div></div>`);
  root.appendChild(ph);
  const chip = el('<div class="fly">serve({ port: 5173 })</div>');
  const file = el(`<div class="fly file">${ic('file', 22)}IMG_2042.jpg <small>3.1 MB</small></div>`);
  root.appendChild(chip); root.appendChild(file);
  const saved = el(`<div class="toast" style="left:560px;top:640px">${ic('check', 18, 2.6)}<div><b>IMG_2042.jpg</b><span>Saved to Downloads</span></div></div>`);
  root.appendChild(saved);
  const note = ph.querySelector('.ph-note');
  const arc = (q, x0, y0, x1, y1, lift) => ({ x: lerp(x0, x1, q), y: lerp(y0, y1, q) - Math.sin(q * Math.PI) * lift });
  return t => {
    head(t, 3.2);
    put(mon, { x: lerp(-120, 0, p(t, 0.2, 0.8)), o: p(t, 0.2, 0.5) });
    put(ph, { x: lerp(140, 0, p(t, 0.35, 0.8)), o: p(t, 0.35, 0.5) });
    put(keys, { s: p(t, 0.8, 0.4, ease.back), o: p(t, 0.8, 0.2) * (1 - p(t, 2.0, 0.3)) });
    const c = p(t, 1.3, 1.0, ease.io), cp = arc(c, 560, 640, 1360, 420, 220);
    put(chip, { x: cp.x, y: cp.y, s: lerp(1, 0.8, c), o: t > 1.3 && t < 2.35 ? 1 : 0 });
    put(note, { y: lerp(-30, 0, p(t, 2.3, 0.4, ease.back)), o: p(t, 2.3, 0.2) });
    const f = p(t, 3.1, 1.1, ease.io), fp = arc(f, 1420, 640, 640, 560, 240);
    put(file, { x: fp.x, y: fp.y, s: lerp(0.9, 1.05, f), o: t > 3.1 && t < 4.25 ? 1 : 0 });
    put(saved, { y: lerp(20, 0, p(t, 4.2, 0.4, ease.back)), o: p(t, 4.2, 0.2) });
  };
});

// 6 — notifications and calls on the PC
scene(30.2, 35.4, root => {
  const head = headline(root, { kicker: 'Notifications & calls', title: 'Your phone, on your PC.', sub: 'Read and reply to SMS. Answer calls with the PC’s mic and speakers.' });
  const mon = el(`<div class="abs" style="left:560px;top:290px">${monitor('<div class="wall"></div>', 900, 520)}</div>`);
  root.appendChild(mon);
  const ph = el(`<div class="phone" style="left:220px;top:380px;width:260px;height:560px"><div class="ph-ui dim lockish">
      <div class="lt">9:41</div>${['Mom · Dinner at 8?', 'Calendar · Standup', 'Bank · OTP hidden'].map(x => `<div class="mini">${x}</div>`).join('')}</div></div>`);
  root.appendChild(ph);
  const toasts = [
    ['message', 'Mom', 'Dinner at 8? Bring the charger you borrowed'],
    ['bell', 'Calendar', 'Standup in 10 minutes'],
  ].map(([icn, a, b], i) => { const e = el(`<div class="toast big">${ic(icn, 20)}<div><b>${a}</b><span>${b}</span></div><small>Galaxy S24</small></div>`); root.appendChild(e); return { e, i }; });
  const call = el(`<div class="call"><div class="cl-av">M</div><div class="cl-t"><b>Mom</b><span class="cl-s">Incoming call · Galaxy S24</span></div>
    <span class="cl-no">${ic('call_end', 22)}</span><span class="cl-yes">${ic('call', 22)}</span></div>`);
  root.appendChild(call);
  const tap = tapper(root);
  return t => {
    head(t, 3.0);
    put(mon, { y: lerp(80, 0, p(t, 0.15, 0.7)), o: p(t, 0.15, 0.5) });
    put(ph, { x: lerp(-100, 0, p(t, 0.3, 0.7)), o: p(t, 0.3, 0.5) });
    toasts.forEach(({ e, i }) => {
      const a = 0.8 + i * 0.6, q = p(t, a, 0.7, ease.io);
      const x = lerp(260, 1050, q), y = lerp(600, 560 + i * 92 - (t > 1.9 ? 0 : 0), q) - Math.sin(q * Math.PI) * 160;
      put(e, { x, y, s: lerp(0.7, 1, q), o: p(t, a, 0.15) });
    });
    const cq = p(t, 2.1, 0.6, ease.back);
    put(call, { x: 1050, y: lerp(820, 380, p(t, 2.1, 0.6)), s: cq, o: clamp(cq) });
    const ans = t > 3.55;
    call.classList.toggle('on', ans);
    call.querySelector('.cl-s').textContent = ans ? `On call · 00:0${Math.min(9, Math.floor((t - 3.55) * 2))} · audio on this PC` : 'Incoming call · Galaxy S24';
    call.querySelector('.cl-yes').style.transform = ans ? 'scale(0)' : `scale(${1 + Math.sin(t * 9) * 0.06})`;
    tap(t, 3.45, ...at(call.querySelector('.cl-yes')));
  };
});

// 7a — NEW: control the PC from the phone
scene(35.4, 42.6, root => {
  const head = headline(root, { kicker: 'Remote screen', isNew: true, title: 'Your PC, in your pocket.', sub: 'Trackpad pointer · pinch zoom · sticky Ctrl/Alt/Shift · dev shortcuts · paste from phone.' });
  const ph = el(`<div class="land" style="left:330px;top:330px"><div class="land-scr">
      <div class="v-top">${ic('chevron_left', 18)}<b>Desk PC</b><span>Trackpad · Sharp</span></div>
      <div class="v-pic"><div class="v-desk">${editor(CODE, { w: 1000, h: 414, palette: true })}</div><div class="v-cur"></div></div>
      <div class="v-kb"><div class="v-row">${['Ctrl', 'Alt', 'Shift', 'Win', 'Esc', 'Tab', '←', '↑', '↓', '→'].map(k => `<span class="chip${k === 'Ctrl' || k === 'Shift' ? ' m' : ''}" data-k="${k}">${k}</span>`).join('')}</div>
        <div class="v-row">${['Copy', 'Paste there', 'Undo', 'Save', 'Ctrl+Shift+P', 'Ctrl+`', 'Ctrl+/'].map(k => `<span class="chip sc">${k}</span>`).join('')}</div></div>
      <div class="v-bar">${[['keyboard', 'Keyboard'], ['mouse', 'Trackpad'], ['clipboard', 'Paste'], ['search', 'Fit']].map(([i, l]) => `<span>${ic(i, 20)}<small>${l}</small></span>`).join('')}</div>
    </div></div>`);
  root.appendChild(ph);
  const fingers = [0, 1].map(() => { const e = el('<div class="finger"></div>'); root.appendChild(e); return e; });
  const keys = el('<div class="keys" style="left:1430px;top:480px"><span class="key">Ctrl</span><span class="plus">+</span><span class="key">Shift</span><span class="plus">+</span><span class="key">P</span></div>');
  root.appendChild(keys);
  const side = el(`<div class="side" style="left:1430px;top:610px">
      <div>${ic('mouse', 20)}Drag = move · Tap = click</div><div>${ic('search', 20)}Pinch = zoom, view follows</div>
      <div>${ic('keyboard', 20)}Ctrl, Alt, Shift stay on</div><div>${ic('clipboard', 20)}Paste sends your clipboard</div></div>`);
  root.appendChild(side);
  const pic = ph.querySelector('.v-pic'), desk = ph.querySelector('.v-desk'), cur = ph.querySelector('.v-cur');
  const kb = ph.querySelector('.v-kb'), pal = ph.querySelector('.ed-pal'), palTxt = ph.querySelector('.pal-txt');
  const ctrl = ph.querySelector('[data-k="Ctrl"]'), shift = ph.querySelector('[data-k="Shift"]');
  const tap = tapper(root);
  // pointer path in picture coordinates (picture is 1000×560 scaled into the phone)
  const path = t => {
    const q = p(t, 0.9, 1.4, ease.io);
    return { x: lerp(300, 560, q) + Math.sin(q * 3.1) * 40, y: lerp(120, 300, q) };
  };
  return t => {
    head(t, 1.0);
    put(ph, { s: lerp(0.85, 1, p(t, 0.1, 0.8, ease.back)), o: p(t, 0.1, 0.4), r: lerp(-8, 0, p(t, 0.1, 0.9)) });
    const c = path(t);
    // zoom around the pointer 2.7–3.6, back out at 4.6
    const z = 1 + 0.8 * p(t, 2.7, 0.8, ease.io) - 0.8 * p(t, 4.4, 0.6, ease.io);
    const sc = 0.948; // picture → phone scale
    desk.style.transformOrigin = `${c.x}px ${c.y}px`;
    desk.style.transform = `scale(${sc * z})`;
    desk.style.transformOrigin = '0 0';
    const ox = c.x * sc - c.x * sc * z, oy = c.y * sc - c.y * sc * z;
    desk.style.transform = `translate(${ox}px,${oy}px) scale(${sc * z})`;
    cur.style.left = `${c.x * sc - 12}px`; cur.style.top = `${c.y * sc - 12}px`;
    put(cur, { o: p(t, 0.7, 0.3), s: t > 2.3 && t < 2.5 ? 0.75 : 1 });
    // finger: drags on the phone below the pointer, then pinches
    const px = 330 + 24, py = 330 + 56;
    const f0 = fingers[0], f1 = fingers[1];
    if (t < 2.7) {
      const fq = p(t, 0.9, 1.4, ease.io);
      f0.style.left = `${px + lerp(340, 520, fq)}px`; f0.style.top = `${py + lerp(240, 330, fq)}px`;
      put(f0, { o: t > 0.8 && t < 2.6 ? 0.85 : 0 }); put(f1, { o: 0 });
    } else {
      const sp = p(t, 2.7, 0.8, ease.io) * 110;
      f0.style.left = `${px + 480 - sp}px`; f0.style.top = `${py + 300 - sp * 0.4}px`;
      f1.style.left = `${px + 540 + sp}px`; f1.style.top = `${py + 330 + sp * 0.4}px`;
      const on = t > 2.7 && t < 3.7 ? 0.85 : 0;
      put(f0, { o: on }); put(f1, { o: on });
    }
    tap(t, 2.35, px + 520, py + 330);
    // keyboard panel, sticky Ctrl + Shift, palette opens on the PC
    const kq = p(t, 4.3, 0.5);
    kb.style.transform = `translateY(${lerp(100, 0, kq)}%)`; kb.style.opacity = kq;
    tap(t, 4.9, ...at(ctrl));
    ctrl.classList.toggle('on', t > 4.95);
    tap(t, 5.25, ...at(shift));
    shift.classList.toggle('on', t > 5.3);
    put(keys, { s: p(t, 5.5, 0.45, ease.back), o: p(t, 5.5, 0.2) });
    put(pal, { o: p(t, 5.7, 0.25), y: lerp(-10, 0, p(t, 5.7, 0.3)) });
    palTxt.textContent = 'Format Document'.slice(0, Math.max(0, Math.floor((t - 5.9) * 18)));
    put(side, { x: lerp(40, 0, p(t, 1.3, 0.6)), o: p(t, 1.3, 0.6) * (1 - p(t, 5.3, 0.3)) });
  };
});

// 7b — NEW: PC1 mic → PC2 (Wispr Flow)
scene(42.6, 49.0, root => {
  const head = headline(root, { kicker: 'Remote mic', isNew: true, title: 'Talk on one PC. Type on the other.', sub: 'Your mic streams into the other PC’s virtual mic — Wispr Flow, Teams and Meet just hear you.' });
  const pc1 = el(`<div class="abs" style="left:120px;top:330px">${monitor(`<div class="viewer"><div class="vw-top"><b>Screen · PC2</b><span class="vw-mic">${ic('mic', 14)}Mic on</span><span>${ic('keyboard', 14)}Keys</span><span>Sharp</span></div>
      <div class="vw-pic">${editor([C('// prompt'), '<span class="typed2"></span>'], { w: 560, h: 300, title: 'notes.md — PC2' })}</div></div>`, 620, 380)}<div class="mlabel">PC1 · you’re here</div></div>`);
  const pc2 = el(`<div class="abs" style="left:1150px;top:330px">${monitor(`<div class="pc2">${editor([C('// prompt'), '<span class="typed"></span><i class="caret"></i>'], { w: 620, h: 380, title: 'notes.md' })}
      <div class="wispr"><span class="ws-dot"></span>Wispr Flow · listening<small>Mic: CABLE Output</small></div></div>`, 620, 380)}<div class="mlabel">PC2 · Wispr Flow</div></div>`);
  root.appendChild(pc1); root.appendChild(pc2);
  const micBtn = el(`<div class="micbig" style="left:250px;top:880px">${ic('mic', 38)}</div>`);
  root.appendChild(micBtn);
  const bars = el(`<div class="bars" style="left:356px;top:892px">${Array.from({ length: 14 }, () => '<i></i>').join('')}</div>`);
  root.appendChild(bars);
  const line = el(`<svg class="beam dashed" width="${W}" height="${H}"><path d="M 770 520 C 900 470, 1020 470, 1150 520" /></svg>`);
  root.appendChild(line);
  const lbl = el(`<div class="tlabel" style="left:860px;top:432px">${ic('shield', 15)}Tailscale · encrypted</div>`);
  root.appendChild(lbl);
  const pk = Array.from({ length: 6 }, () => { const e = el('<div class="pkt"></div>'); root.appendChild(e); return e; });
  const lp = line.querySelector('path'), llen = lp.getTotalLength();
  const typed = pc2.querySelector('.typed'), typed2 = pc1.querySelector('.typed2'), vmic = pc1.querySelector('.vw-mic');
  const TEXT = 'Add retry with exponential backoff to the upload client, and log every failed attempt with the file name.';
  const barEls = [...bars.querySelectorAll('i')];
  const tap = tapper(root);
  return t => {
    head(t, 1.1);
    put(pc1, { x: lerp(-100, 0, p(t, 0.15, 0.7)), o: p(t, 0.15, 0.5) });
    put(pc2, { x: lerp(100, 0, p(t, 0.3, 0.7)), o: p(t, 0.3, 0.5) });
    tap(t, 0.9, ...at(vmic));
    put(vmic, { s: t > 0.95 ? 1 : 0.001, o: t > 0.95 ? 1 : 0 });
    put(micBtn, { s: p(t, 1.0, 0.5, ease.back) * (1 + (t > 1.3 && t < 5.6 ? Math.sin(t * 6) * 0.04 : 0)), o: p(t, 1.0, 0.3) });
    const talking = t > 1.3 && t < 5.4;
    barEls.forEach((b, i) => {
      const h = talking ? 10 + 46 * Math.abs(Math.sin(t * 7.3 + i * 0.9) * Math.sin(t * 2.1 + i * 0.37)) * (0.6 + rnd(i + Math.floor(t * 12)) * 0.4) : 6;
      b.style.height = `${h}px`;
    });
    put(bars, { o: p(t, 1.1, 0.4) });
    lp.style.strokeDashoffset = `${llen * (1 - p(t, 0.9, 0.6))}`;
    put(lbl, { o: p(t, 1.2, 0.5) });
    pk.forEach((e, i) => {
      const q = ((t - 1.3) / 1.1 + i / pk.length) % 1;
      const pt = lp.getPointAtLength(llen * q);
      e.style.left = `${pt.x - 9}px`; e.style.top = `${pt.y - 9}px`;
      put(e, { o: talking ? Math.sin(q * Math.PI) : 0, s: 0.7 + Math.sin(q * Math.PI) * 0.5 });
    });
    const n = Math.floor(clamp((t - 1.9) / 3.4) * TEXT.length);
    typed.textContent = TEXT.slice(0, n);
    typed2.textContent = TEXT.slice(0, Math.max(0, n - 6)); // the picture lags a little
  };
});

// 8 — command palette
scene(49.0, 52.6, root => {
  const head = headline(root, { kicker: 'Command palette', title: 'Just type it.', sub: 'Understands typos, synonyms and delays. Ctrl+K — or just start typing.' });
  const pal = el(`<div class="cpal"><div class="cp-in">${ic('search', 22)}<span class="cp-txt"></span><i class="caret"></i></div>
      <div class="cp-rows">
        <div class="cp-row on">${ic('power', 20)}<div><b>Shut down Desk PC in 30 min</b><span>Action · Ethernet · AC</span></div><kbd>Enter</kbd></div>
        <div class="cp-row">${ic('power', 20)}<div><b>Shut down Laptop in 30 min</b><span>Action · Wi-Fi · 64%</span></div></div>
        <div class="cp-row">${ic('sleep', 20)}<div><b>Sleep Desk PC in 30 min</b><span>Action</span></div></div>
      </div></div>`);
  root.appendChild(pal);
  const txt = pal.querySelector('.cp-txt'), rows = [...pal.querySelectorAll('.cp-row')];
  const done = el(`<div class="pill okp" style="left:700px;top:880px">${ic('timer', 20)}Desk PC shuts down in 30 min · Undo</div>`);
  root.appendChild(done);
  return t => {
    head(t, 0.9);
    put(pal, { y: lerp(40, 0, p(t, 0.1, 0.6)), o: p(t, 0.1, 0.4), s: lerp(0.96, 1, p(t, 0.1, 0.6)) });
    txt.textContent = 'shutdown pc in 30'.slice(0, Math.floor(clamp((t - 0.5) / 1.0) * 17));
    rows.forEach((r, i) => put(r, { y: lerp(12, 0, p(t, 1.1 + i * 0.1, 0.35)), o: p(t, 1.1 + i * 0.1, 0.3) }));
    rows[0].classList.toggle('hit', t > 2.2 && t < 2.45);
    put(done, { s: p(t, 2.4, 0.45, ease.back), o: p(t, 2.4, 0.2) });
  };
});

// 9 — outro
scene(52.6, DURATION, root => {
  const row = el('<div class="orow"></div>');
  root.appendChild(row);
  const chips = ['Only your Tailscale devices', 'Paired one by one', 'Allow · Ask · Deny per device', 'No cloud account', '~10 MB'].map((c, i) => {
    const e = el(`<div class="ochip">${ic(['shield', 'key', 'check', 'orbit', 'leaf'][i], 18)}${c}</div>`); row.appendChild(e); return e;
  });
  const logo = el(`<div class="outro"><div class="logo sm">${ic('orbit', 64, 1.6)}</div><h1>Orbit</h1><p>Windows · Android · Wear OS</p></div>`);
  root.appendChild(logo);
  const fade = el('<div class="black"></div>');
  root.appendChild(fade);
  return t => {
    chips.forEach((c, i) => {
      const q = p(t, 0.1 + i * 0.1, 0.5, ease.back);
      put(c, { y: lerp(30, 0, q), o: clamp(q) });
    });
    put(logo, { s: lerp(0.8, 1, p(t, 0.4, 0.8, ease.back)), o: p(t, 0.4, 0.5) });
    fade.style.opacity = p(t, DURATION - 52.6 - 0.6, 0.6, ease.lin);
  };
});

// background: drifting dots + glow
const bg = document.getElementById('bg');
const dots = Array.from({ length: 70 }, (_, i) => {
  const e = el('<i class="bgdot"></i>'); bg.appendChild(e);
  return { e, x: rnd(i) * W, y: rnd(i + 99) * H, s: 1 + rnd(i + 7) * 2, v: 6 + rnd(i + 3) * 14 };
});
const glow = document.getElementById('glow');

window.render = t => {
  dots.forEach(d => {
    d.e.style.transform = `translate(${d.x}px,${(d.y - t * d.v + H * 4) % H}px) scale(${d.s})`;
    d.e.style.opacity = 0.18 + 0.2 * Math.sin(t * 0.8 + d.x);
  });
  const hero = t > 35.4 && t < 49 ? 1 : 0;
  glow.style.transform = `translate(${Math.sin(t * 0.3) * 120}px,${Math.cos(t * 0.25) * 60}px)`;
  glow.style.opacity = 0.55 + hero * 0.35;
  glow.classList.toggle('hero', !!hero);
  for (const s of scenes) {
    const lt = t - s.a, dur = s.b - s.a;
    const vis = t >= s.a - 0.01 && t < s.b + 0.4;
    s.root.style.display = vis ? 'block' : 'none';
    if (!vis) continue;
    const inQ = p(lt, 0, 0.35), outQ = p(lt, dur, 0.4, ease.io);
    s.root.style.opacity = s.a === 0 ? (1 - outQ) : inQ * (1 - outQ);
    s.root.style.transform = `scale(${lerp(1, 1.04, outQ)})`;
    s.draw(Math.max(0, lt), dur);
  }
};
window.DURATION = DURATION;
window.render(0);
