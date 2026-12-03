// SPDX-License-Identifier: GPL-3.0-or-later
// Orbit — "one place" cut (30 s). One continuous stage: scattered devices gather around the Orbit hub, then one
// action per beat travels from the hub to a device. Deterministic render(t) for render.mjs. Globals: I (icons).

const W = 1920, H = 1080, CX = 960, CY = 470, RX = 540, RY = 255;
const DURATION = 30;
const clamp = (x, a = 0, b = 1) => Math.min(b, Math.max(a, x));
const lerp = (a, b, q) => a + (b - a) * q;
const ease = {
  out: t => 1 - Math.pow(1 - t, 3),
  io: t => (t < 0.5 ? 4 * t * t * t : 1 - Math.pow(-2 * t + 2, 3) / 2),
  back: t => { const c1 = 1.70158, c3 = c1 + 1; return 1 + c3 * Math.pow(t - 1, 3) + c1 * Math.pow(t - 1, 2); },
};
const p = (t, a, d, e = ease.out) => e(clamp((t - a) / d));
const win = (t, a, b, f = 0.3) => p(t, a, f) * (1 - p(t, b - f, f)); // 0→1 in, 1→0 out
const el = html => { const d = document.createElement('div'); d.innerHTML = html.trim(); return d.firstElementChild; };
const ic = (n, s = 24, sw = 2) => `<svg viewBox="0 0 24 24" width="${s}" height="${s}" fill="none" stroke="currentColor" stroke-width="${sw}" stroke-linecap="round" stroke-linejoin="round">${I[n] || ''}</svg>`;
const put = (e, { x = 0, y = 0, s = 1, r = 0, o = 1 } = {}) => {
  e.style.transform = `translate(${x}px,${y}px) rotate(${r}deg) scale(${s})`;
  e.style.opacity = o;
};
const stage = document.getElementById('stage');
const add = h => { const e = el(h); stage.appendChild(e); return e; };

// ---- devices around the hub
const DEV = [
  { id: 'pc', name: 'Desk PC', icon: 'pc', a: 180, bat: null, scatter: [180, 140] },
  { id: 'laptop', name: 'Laptop', icon: 'laptop', a: 238, bat: 64, scatter: [520, 860] },
  { id: 'phone', name: 'Phone', icon: 'phone', a: 302, bat: 92, scatter: [1500, 160] },
  { id: 'watch', name: 'Watch', icon: 'watch', a: 0, bat: 58, scatter: [1780, 620] },
  { id: 'tablet', name: 'Tablet', icon: 'tablet', a: 58, bat: 81, scatter: [1320, 900] },
  { id: 'buds', name: 'Earbuds', icon: 'headphones', a: 122, bat: 47, scatter: [140, 760] },
];
const pos = d => { const r = d.a * Math.PI / 180; return [CX + Math.cos(r) * RX, CY + Math.sin(r) * RY]; };

const svg = add(`<svg class="links" width="${W}" height="${H}">${DEV.map(() => '<line/>').join('')}</svg>`);
const lines = [...svg.querySelectorAll('line')];
const pulseRing = add('<div class="pulse"></div>');
const hub = add(`<div class="hub">${ic('orbit', 78, 1.6)}</div>`);
DEV.forEach(d => {
  d.el = add(`<div class="dev">
    <div class="tile">${ic(d.icon, 50, 1.7)}<div class="ovl">${ic('lock', 40, 2)}</div><div class="scr"><i></i><i></i><i></i><i></i><b class="cur"></b></div></div>
    <div class="nm">${d.name}</div><div class="bat"><b>0</b>%</div><span class="dot"></span></div>`);
  d.tile = d.el.querySelector('.tile');
  d.ovl = d.el.querySelector('.ovl');
  d.scr = d.el.querySelector('.scr');
  d.batEl = d.el.querySelector('.bat');
  d.dotEl = d.el.querySelector('.dot');
  d.waves = [0, 1, 2].map(() => add('<div class="wv"></div>'));
});
const by = id => DEV.find(d => d.id === id);

// action chips: travel from a source point to a device
const chips = Array.from({ length: 7 }, () => add('<div class="chip"><span></span><b></b></div>'));
function chip(i, t, a, from, to, icon, label, dur = 0.75) {
  const c = chips[i];
  const q = p(t, a, dur, ease.io);
  const on = t >= a && t < a + dur + 0.25;
  const x = lerp(from[0], to[0], q), y = lerp(from[1], to[1], q) - Math.sin(q * Math.PI) * 40;
  if (c._l !== label) { c.querySelector('span').innerHTML = ic(icon, 20, 2.2); c.querySelector('b').textContent = label; c._l = label; }
  put(c, { x: x - 70, y: y - 24, s: lerp(0.6, 1, p(t, a, 0.2, ease.back)) * (1 - p(t, a + dur, 0.25) * 0.5), o: on ? 1 - p(t, a + dur, 0.25) : 0 });
  return q;
}

// captions
const cap = add('<div class="cap"><h1></h1><p></p></div>');
const capH = cap.querySelector('h1'), capP = cap.querySelector('p');
const title = add('<div class="title"><h1></h1></div>');
const titleH = title.querySelector('h1');
const CAPS = [
  [5.6, 8.1, 'Lock.', 'Any PC, one tap — from anywhere.'],
  [8.1, 10.6, 'Wake.', 'Turn the desktop on from the sofa.'],
  [10.6, 13.1, 'Ring.', 'Find your phone from your wrist.'],
  [13.1, 15.6, 'Check.', 'Every battery, at a glance.'],
  [15.6, 18.1, 'Share.', 'Copy on one. Paste on another.'],
  [18.1, 21.2, 'Control.', 'Your PC’s screen, on your phone.'],
  [21.2, 24.8, 'All of it.', 'From one place.'],
];
const outro = add(`<div class="outro"><h1>Orbit</h1><p>Every device. One place.</p><small>Windows · Android · Wear OS · over your own Tailscale</small></div>`);
const black = add('<div class="black"></div>');

// background dots
const rnd = n => { const x = Math.sin(n * 127.1 + 311.7) * 43758.5453; return x - Math.floor(x); };
const bg = document.getElementById('bg');
const dots = Array.from({ length: 50 }, (_, i) => { const e = el('<i class="bgdot"></i>'); bg.appendChild(e); return { e, x: rnd(i) * W, y: rnd(i + 99) * H, v: 5 + rnd(i + 3) * 10 }; });

window.render = t => {
  dots.forEach(d => { d.e.style.transform = `translate(${d.x}px,${(d.y - t * d.v + H * 4) % H}px)`; d.e.style.opacity = 0.12 + 0.12 * Math.sin(t * 0.7 + d.x); });

  // --- gather: scattered (0–3) → ring (3–4.3); outro collapses into the hub (25–26)
  const gather = p(t, 3.0, 1.3, ease.io), collapse = p(t, 25.0, 0.9, ease.io);
  const hubIn = p(t, 2.9, 0.7, ease.back);
  DEV.forEach((d, i) => {
    const [rx, ry] = pos(d);
    const appear = p(t, 0.25 + i * 0.28, 0.5, ease.back);
    const drift = (1 - gather) * Math.sin(t * 1.3 + i) * 10;
    let x = lerp(d.scatter[0], rx, gather) + drift, y = lerp(d.scatter[1], ry, gather) + drift * 0.6;
    x = lerp(x, CX, collapse); y = lerp(y, CY, collapse);
    d.x = x; d.y = y;
    let s = appear * (1 - collapse * 0.7);
    if (d.id === 'phone') s *= 1 + 0.55 * win(t, 18.2, 21.0, 0.45);
    let r = 0;
    if (d.id === 'phone' && t > 11.3 && t < 12.9) r = Math.sin((t - 11.3) * 40) * 7;
    if (d.id === 'buds' && t > 22.6 && t < 23.6) r = Math.sin((t - 22.6) * 40) * 7;
    put(d.el, { x: x - 75, y: y - 75, s, r, o: clamp(appear) * (1 - p(t, 25.4, 0.4)) });
  });
  put(hub, { x: CX - 80, y: CY - 80, s: hubIn * (1 + 0.06 * Math.sin(t * 3) * (t > 4.3 && t < 25 ? 1 : 0)) * (1 + collapse * 0.25), o: clamp(hubIn) });

  // links hub → device
  DEV.forEach((d, i) => {
    const l = lines[i], q = p(t, 3.6 + i * 0.08, 0.6);
    const ex = lerp(CX, d.x, q), ey = lerp(CY, d.y, q);
    l.setAttribute('x1', CX); l.setAttribute('y1', CY); l.setAttribute('x2', ex); l.setAttribute('y2', ey);
    const active = d.active || 0;
    l.style.opacity = (0.35 + 0.65 * active) * q * (1 - collapse);
    l.style.stroke = active > 0.05 ? '#a5b4fc' : '#3f3f46';
    l.style.strokeWidth = 1.5 + active * 1.5;
    d.active = 0;
  });

  // intro / gather titles
  const t1 = win(t, 0.6, 3.1, 0.4), t2 = win(t, 3.5, 5.6, 0.4);
  const tt = t < 3.3 ? 'So many devices.' : 'One place for all of them.';
  if (titleH.textContent !== tt) titleH.textContent = tt;
  put(title, { y: lerp(16, 0, t < 3.3 ? p(t, 0.6, 0.5) : p(t, 3.5, 0.5)), o: t < 3.3 ? t1 : t2 });

  const hubP = [CX, CY];
  // --- beats
  // Lock laptop
  const lap = by('laptop'), pc = by('pc'), ph = by('phone'), wt = by('watch'), bu = by('buds'), tb = by('tablet');
  if (t > 5.8 && t < 7.0) lap.active = 1;
  chip(0, t, 5.8, hubP, [lap.x, lap.y], 'lock', 'Lock');
  const locked = t > 6.6 && t < 21.4;
  lap.ovl.style.opacity = t < 6.6 ? 0 : locked ? p(t, 6.6, 0.25) : 1 - p(t, 21.4, 0.3);
  lap.tile.classList.toggle('dim', locked);
  // Wake desktop: off until 9.0
  const pcOn = t > 9.0 || t < 3.0;
  pc.tile.classList.toggle('off', !pcOn);
  pc.tile.classList.toggle('glow', t > 9.0 && t < 10.6);
  if (t > 8.3 && t < 9.4) pc.active = 1;
  chip(1, t, 8.3, hubP, [pc.x, pc.y], 'wake', 'Wake');
  // Ring phone from the watch
  if (t > 10.8 && t < 11.8) { wt.active = 1; ph.active = 1; }
  chip(2, t, 10.8, [wt.x, wt.y], [ph.x, ph.y], 'ring', 'Ring', 0.6);
  // Check: pulse from the hub, batteries count up
  const chk = p(t, 13.3, 0.9);
  put(pulseRing, { x: CX - 100, y: CY - 100, s: lerp(0.6, 6, chk), o: t > 13.3 && t < 14.4 ? (1 - chk) * 0.7 : 0 });
  DEV.forEach(d => {
    if (t > 13.3 && t < 14.3) d.active = 1;
    const show = p(t, 13.5, 0.35) * (1 - p(t, 24.6, 0.3));
    d.batEl.style.opacity = d.bat == null ? 0 : show;
    if (d.bat != null) {
      const v = Math.round(d.bat * p(t, 13.6, 1.0));
      d.batEl.querySelector('b').textContent = v;
      d.batEl.classList.toggle('low', d.bat < 50);
    }
  });
  // Share: clipboard Desk PC → hub → phone
  if (t > 15.8 && t < 17.2) { pc.active = 1; ph.active = 1; }
  const s1 = p(t, 15.8, 0.55, ease.io), s2 = p(t, 16.35, 0.6, ease.io);
  const shareFrom = t < 16.35 ? [pc.x, pc.y] : hubP, shareTo = t < 16.35 ? hubP : [ph.x, ph.y];
  chip(3, t, t < 16.35 ? 15.8 : 16.35, shareFrom, shareTo, 'clipboard', 'npm run dev', t < 16.35 ? 0.55 : 0.6);
  void s1; void s2;
  ph.tile.classList.toggle('pasted', t > 16.95 && t < 18.0);
  // Control: phone shows the PC's screen
  const ctl = win(t, 18.3, 21.0, 0.35);
  ph.scr.style.opacity = ctl;
  const cq = clamp((t - 18.6) / 2.2);
  ph.scr.querySelector('.cur').style.transform = `translate(${18 + Math.sin(cq * 5) * 26 + cq * 30}px,${24 + Math.cos(cq * 4) * 16}px)`;
  if (t > 18.3 && t < 21.0) { ph.active = 0.7; pc.active = 0.7; }
  // Montage: actions fire everywhere
  const M = [[21.3, 'pc', 'sleep', 'Sleep'], [21.65, 'tablet', 'mute', 'Mute'], [22.0, 'watch', 'play', 'Pause'], [22.3, 'buds', 'ring', 'Find'], [22.65, 'laptop', 'upload', 'Send'], [23.0, 'phone', 'message', 'Reply']];
  M.forEach(([a, id, icon, label], i) => {
    const d = by(id);
    if (t > a && t < a + 0.8) d.active = 1;
    if (i < 3) chip(4 + i, t, a, hubP, [d.x, d.y], icon, label, 0.6);
  });
  // second half of the montage reuses the first chips once they are done
  M.slice(3).forEach(([a, id, icon, label], i) => { const d = by(id); if (t >= a) chip(i, t, a, hubP, [d.x, d.y], icon, label, 0.6); });

  // ripples: phone ringing, earbuds found
  DEV.forEach(d => {
    const ringing = (d.id === 'phone' && t > 11.3 && t < 12.9) || (d.id === 'buds' && t > 22.6 && t < 23.6);
    d.waves.forEach((w, i) => {
      const q = ((t / 1.0) + i / 3) % 1;
      put(w, { x: d.x - 90, y: d.y - 90, s: lerp(0.8, 2.0, q), o: ringing ? (1 - q) * 0.6 : 0 });
    });
  });

  // caption
  const c = CAPS.find(([a, b]) => t >= a && t < b);
  if (c) {
    if (capH.textContent !== c[2]) { capH.textContent = c[2]; capP.textContent = c[3]; }
    const q = p(t, c[0], 0.35, ease.back), out = p(t, c[1] - 0.25, 0.25);
    put(cap, { y: lerp(20, 0, q), o: clamp(q) * (1 - out) });
  } else put(cap, { o: 0 });

  // outro
  const oq = p(t, 25.7, 0.8, ease.back);
  put(outro, { y: lerp(30, 0, oq), o: clamp(oq) });
  black.style.opacity = p(t, DURATION - 0.6, 0.6);
};
window.DURATION = DURATION;
window.render(0);
