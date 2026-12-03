// SPDX-License-Identifier: GPL-3.0-or-later
// Orbit in 60 s — one explainer for new users on the 2.6 UI. Real dashboard stills (capture-60.mjs, demo agent) in a
// Windows window; the phone, watch and widgets are HTML mockups of the Android app (HomeScreen.kt, DeviceCard.kt,
// MediaPlayer.kt, the Wear home and the widgets); connections/security are motion graphics. Every claim is in
// docs/FEATURES.md. Deterministic render(t) for render.mjs. Globals: I (icons), IMG (stills), BOX (target boxes).

const W = 1920, H = 1080, DURATION = 60;
const VW = 1040, VH = 760, HDR = BOX.headerH || 60, PAGE_H = BOX.pageH || 1440;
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
// keyframes [[t, a, b, …], …] → values eased between neighbours (hold = repeat a key)
function kf(keys, t, e = ease.io) {
  if (t <= keys[0][0]) return keys[0].slice(1);
  for (let i = 1; i < keys.length; i++) {
    if (t < keys[i][0]) {
      const a = keys[i - 1], b = keys[i], q = e((t - a[0]) / (b[0] - a[0]));
      return a.slice(1).map((v, j) => lerp(v, b[j + 1], q));
    }
  }
  return keys.at(-1).slice(1);
}
const C = (k, dx = 0, dy = 0) => [BOX[k].x + BOX[k].w / 2 + dx, BOX[k].y + BOX[k].h / 2 + dy];
const stage = document.getElementById('stage');
const add = h => { const e = el(h); stage.appendChild(e); return e; };
const center = e => { const r = e.getBoundingClientRect(); return [r.left + r.width / 2, r.top + r.height / 2]; };

// Sound cues for music-60.py: tap = click/tap, chime = something happened, whoosh = scene change, ring = phone rings.
const SFX = [];
const sfx = (kind, t) => SFX.push([kind, t]);

// ------------------------------------------------------------------ background
const rnd = n => { const x = Math.sin(n * 127.1 + 311.7) * 43758.5453; return x - Math.floor(x); };
const bg = document.getElementById('bg');
const dots = Array.from({ length: 60 }, (_, i) => { const e = el('<i class="bgdot"></i>'); bg.appendChild(e); return { e, x: rnd(i) * W, y: rnd(i + 99) * H, v: 5 + rnd(i + 3) * 10 }; });
const glow = document.getElementById('glow');

// ------------------------------------------------------------------ captions
const cap = add('<div class="cap"><h1></h1><p></p></div>');
const capH = cap.querySelector('h1'), capP = cap.querySelector('p');
const CAPS = [
  [4.9, 8.4, 'Every device, live, at a glance.', 'Charging first · battery · network · ping'],
  [8.4, 12.3, 'PC asleep? Wake it in one tap.', 'Wake-on-LAN from your PC, phone or watch'],
  [12.5, 16.0, 'Lock every PC. Find your phone.', 'Quick buttons and scenes, one tap each'],
  [16.0, 19.5, 'Shut down — with Undo.', 'No “Are you sure?” · 5 s to take it back'],
  [19.7, 24.3, 'Control music on any device.', 'Play, skip, seek — and switch speakers'],
  [24.5, 27.6, 'See who’s calling, on your PC.', 'Answer, decline or dial · the call stays on your phone'],
  [27.6, 30.0, 'Read and reply to texts.', 'Your phone’s SMS, right on the PC'],
  [30.0, 32.5, 'One-time codes? Copied in one click.', 'Phone notifications, mirrored to your PC'],
  [32.7, 35.8, 'See and control any PC.', 'From your phone or another PC'],
  [35.8, 38.7, 'Talk here. It types there.', 'Your mic on the other PC — Wispr Flow works'],
  [38.9, 43.7, 'Files and clipboard, both ways.', 'Drop a file on a device, or just copy'],
  [43.9, 49.0, 'Works anywhere. Even without internet.', 'Tailscale · home network · Bluetooth'],
  [49.1, 52.3, 'Private, signed, and self-updating.', 'Only your devices · signed releases only'],
  [52.3, 55.4, 'On your phone, watch and widgets.', 'Quick buttons wherever you are'],
];

// ------------------------------------------------------------------ intro: devices gather around Orbit
const CX = 960, CY = 420, RX = 470, RY = 230;
const DEV = [
  { name: 'Desk PC', icon: 'pc', a: 165, sc: [190, 160] },
  { name: 'Laptop', icon: 'laptop', a: 218, sc: [560, 900] },
  { name: 'Galaxy Buds2 Pro', icon: 'headphones', a: 270, sc: [1240, 930] },
  { name: 'Pixel 8', icon: 'phone', a: 322, sc: [1560, 170] },
  { name: 'Galaxy Watch6', icon: 'watch', a: 15, sc: [1760, 660] },
];
const introLinks = add(`<svg class="links" width="${W}" height="${H}">${DEV.map(() => '<line/>').join('')}</svg>`);
const introLines = [...introLinks.querySelectorAll('line')];
const hub = add(`<div class="hub">${ic('orbit', 76, 1.6)}</div>`);
DEV.forEach(d => { d.el = add(`<div class="dev"><div class="tile">${ic(d.icon, 50, 1.7)}</div><div class="nm">${d.name}</div></div>`); });
const title = add('<div class="title"><h1>Orbit</h1><h2>All your devices, one place.</h2><small>Windows PCs · Android phone · Wear OS watch · earbuds</small></div>');

// ------------------------------------------------------------------ PC window with dashboard stills
const pc = add(`<div class="win"><div class="wbar">${ic('orbit', 16, 2)}Orbit<span class="ctl"><span>—</span><span>☐</span><span>✕</span></span></div>
  <div class="vp"><div class="cam"></div></div></div>`);
const cam = pc.querySelector('.cam');
const SHOT_NAMES = ['devfull-0', 'devfull-1', 'quick-0', 'quick-lock', 'undo-0', 'undo-1', 'undo-2', 'media-0', 'media-1', 'media-2',
  'call-0', 'call-1', 'sms-1', 'sms-2', 'notif-0', 'notif-1', 'screen-2', 'drop-pre', 'drop-0'];
const shots = {};
for (const n of SHOT_NAMES) {
  const i = document.createElement('img');
  i.className = 'shot'; i.src = IMG[n];
  if (n.startsWith('devfull')) i.style.height = PAGE_H + 'px';
  cam.appendChild(i); shots[n] = i;
}
const hdr = el(`<div class="hdr" style="height:${HDR}px"><img src="${IMG.home}"></div>`); cam.appendChild(hdr);
const hls = Array.from({ length: 3 }, () => { const e = el('<div class="hl"></div>'); cam.appendChild(e); return e; });
const rip = el('<div class="rip"></div>'); cam.appendChild(rip);
const CURSOR_SVG = '<svg width="26" height="26" viewBox="0 0 24 24"><path d="M4 2l15 9.5-6.6 1.4L9.2 19z" fill="#fafafa" stroke="#09090b" stroke-width="1.6" stroke-linejoin="round"/></svg>';
const cur = el(`<div class="cur">${CURSOR_SVG}</div>`); cam.appendChild(cur);
const dropMark = el('<div class="mark"></div>'); cam.appendChild(dropMark);

const S0 = Math.max(0, BOX.devicesY - HDR - 44), SMAX = PAGE_H - VH;
// [t, shot, fade s, slide px (scroll-like transition)]
const SHOTS = [
  [0, 'devfull-0', 0], [10.05, 'devfull-1', 0.08],
  [13.05, 'quick-0', 0.15], [13.95, 'quick-lock', 0.08],
  [16.0, 'undo-0', 0.35, 70], [17.3, 'undo-1', 0.08], [18.55, 'undo-2', 0.08],
  [19.6, 'media-0', 0.35, -70], [21.05, 'media-1', 0.1], [22.35, 'media-2', 0.1],
  [24.4, 'call-0', 0.3], [26.05, 'call-1', 0.08],
  [27.6, 'sms-1', 0.3], [28.6, 'sms-2', 0.25],
  [30.0, 'notif-0', 0.3], [30.95, 'notif-1', 0.08],
  [32.6, 'screen-2', 0.35],
  [38.8, 'drop-pre', 0.35, 70], [40.35, 'drop-0', 0.1], [41.2, 'drop-pre', 0.2],
];
const SCROLL = [[0, 0], [5.4, 0], [6.4, S0], [8.4, S0], [9.1, SMAX], [12.4, SMAX], [12.95, 0]];
const CAM = [[0, 1, 520, 380], [6.3, 1, 520, 380], [7.0, 1.35, 385, 281], [8.4, 1.35, 385, 281], [9.1, 1.3, 430, 470], [11.9, 1.3, 430, 470],
  [12.5, 1, 520, 380], [13.1, 1, 520, 380], [13.5, 1.5, 346, 330], [15.85, 1.5, 346, 330], [16.25, 1.12, 520, 421], [19.4, 1.12, 520, 421],
  [19.85, 1.6, 325, 238], [23.9, 1.6, 325, 238], [24.35, 1, 520, 380],
  [24.7, 1.1, 520, 345], [27.4, 1.1, 520, 345], [27.85, 1, 520, 380], [29.8, 1, 520, 380], [30.25, 1.3, 640, 468], [32.3, 1.3, 640, 468],
  [32.75, 1, 520, 380], [44, 1, 520, 380]];
const wakeVp = () => C('wake', 0, -SMAX);
const CUR = [[0, 760, 700], [9.0, 760, 700], [9.85, ...wakeVp()], [10.6, ...wakeVp()], [11.4, wakeVp()[0] + 70, wakeVp()[1] + 50],
  [13.0, 520, 560], [13.75, ...C('qLock')], [14.0, ...C('qLock')], [14.55, ...C('qFind')], [14.9, ...C('qFind')], [15.6, ...C('qNight', 0, 20)],
  [16.3, 600, 420], [17.1, ...C('shut')], [17.4, ...C('shut')], [18.3, ...C('undoBtn')], [18.6, ...C('undoBtn')], [19.3, C('undoBtn')[0] + 50, C('undoBtn')[1] - 30],
  [19.9, 470, 330], [20.85, ...C('npOut')], [21.2, ...C('npOut')], [22.1, ...C('npPick')], [22.45, ...C('npPick')], [23.6, C('npPick')[0] + 90, C('npPick')[1] + 60],
  [24.7, 520, 300], [25.8, ...C('answer')], [26.2, ...C('answer')], [27.3, 380, 230],
  [29.6, 760, 420], [30.7, ...C('code')], [31.0, ...C('code')], [32.3, C('code')[0] + 40, C('code')[1] + 40],
  [33.1, 420, 420], [34.0, 300, 360], [34.9, 520, 470], [35.75, ...C('mic')], [37.6, ...C('mic')], [38.4, 600, 200]];
const CLICKS = [10.0, 13.85, 14.7, 17.25, 18.5, 21.0, 22.3, 26.0, 30.9];
CLICKS.forEach(t => sfx('tap', t));
[10.1, 13.95, 17.35, 18.6, 22.4, 26.1, 31.0].forEach(t => sfx('chime', t));
const CUR_ON = [[9.0, 12.2], [13.0, 19.45], [19.8, 24.25], [24.6, 32.45], [33.0, 38.6]];
const HL = [ // [from, to, box key, page coords?, slot]
  [6.6, 8.35, 'chgLaptop', true, 0], [6.9, 8.35, 'netLaptop', true, 1], [36.0, 38.6, 'mic', false, 2],
];
const WIN = [[0, 150, 1150, 0.94, 0], [3.95, 150, 1150, 0.94, 0], [4.75, 150, 236, 1, 1], [24.15, 150, 236, 1, 1], [24.85, 440, 236, 1, 1],
  [32.35, 440, 236, 1, 1], [33.05, 150, 236, 1, 1], [43.55, 150, 236, 1, 1], [44.25, 150, 1150, 0.94, 0]];

// ------------------------------------------------------------------ phone (Android Home)
const bcol = b => b.dim ? 'var(--faint)' : (b.charging || b.status === 'Full') ? 'var(--ok)' : b.lvl < 15 ? 'var(--bad)' : b.lvl <= 30 ? 'var(--warn)' : 'var(--text)';
const bicon = b => b.charging ? 'battery_charging' : b.lvl >= 70 ? 'battery_full' : b.lvl >= 30 ? 'battery_medium' : 'battery_low';
const achip = c => `<span class="ach">${ic(c.icon, 14, 2)}${c.name}${c.v ? ` <span class="v" style="color:${c.charging ? 'var(--ok)' : 'var(--text)'}">${c.v}</span>${c.charging ? `<span style="color:var(--ok)">${ic('battery_charging', 12, 2)}</span>` : ''}` : ' <span class="v" style="color:var(--faint)">Not connected</span>'}</span>`;
function pcard(d) {
  const b = d.bat;
  return `<div class="pc-card${d.online ? '' : ' off'}"${d.id ? ` id="${d.id}"` : ''}>
    <div class="pc-hd"><div class="kt">${ic(d.icon, 21, 1.8)}</div>
      <div class="pc-nm"><div class="n">${d.name}${d.tag ? `<span class="tag">${d.tag}</span>` : ''}</div>
      <div class="m">${ic(d.netIcon, 14, 2)}<span>${d.net}</span></div></div>
      ${d.ac ? `<span class="ac">${ic('plug', 14, 2)}AC</span>` : ''}<i class="sd${d.online ? ' on' : ''}"></i></div>
    ${b ? `<div class="bm"><span style="color:${bcol(b)}">${ic(bicon(b), 16, 2)}</span><div class="bar"><b style="width:${b.lvl}%;background:${bcol(b)}">${b.charging ? '<i class="shine"></i>' : ''}</b></div><span style="color:${bcol(b)}">${b.status}</span></div>` : ''}
    ${d.media ? `<div class="il">${ic('headphones', 16, 2)}<span>${d.media}</span>${ic('pause', 18, 2)}</div>` : ''}
    ${d.chips ? `<div class="chips">${d.chips.map(achip).join('')}</div>` : ''}
    ${d.wake ? `<div class="acts"><div class="as wide" id="${d.id}-wake"><span class="wi">${ic('wake', 18, 2)}</span><span>Wake</span></div></div>`
      : d.actions ? `<div class="acts">${d.actions.map(([i, l]) => `<div class="as">${ic(i, 18, 2)}<span>${l}</span></div>`).join('')}</div>` : ''}
  </div>`;
}
const npCard = (id, art, line, sub, out, el0, dur, frac, playing = true) => `<div class="np" id="${id}"><div class="r1"><div class="art" style="background:${art}"></div>
  <div class="tt"><b>${line}</b><small>${sub}</small></div><div class="ctr"><span>${ic('previous', 18, 2)}</span><span class="pp">${ic(playing ? 'pause' : 'play', 20, 2)}</span><span>${ic('next', 18, 2)}</span></div></div>
  <div class="tl"><span>${el0}</span><div class="tb"><b style="width:${frac}%"></b></div><span>${dur}</span></div>
  <span class="out">${ic('speaker', 14, 2)}${out}${ic('chevron_right', 14, 2)}</span></div>`;
const phone = add(`<div class="phone"><div class="scr">
  <div class="sb"><span>9:41</span><span class="punch"></span><span class="r">${ic('wifi', 14, 2.4)}${ic('battery_full', 16, 2)}</span></div>
  <div class="ptop"><div class="logo">${ic('orbit', 18, 2)}</div><div class="t"><b>Orbit</b><small>4 of 6 online · 2 charging</small></div>
    <span class="ib">${ic('refresh', 20, 2)}</span><span class="ib">${ic('ellipsis', 20, 2)}</span></div>
  <div class="search">${ic('search', 18, 2)}Search or type “lock laptop”</div>
  <div class="plist"><div class="pin">
    <div class="ev" id="p-ev"><div class="r1">${ic('bell', 18, 2)}<div><b>This phone is ringing</b><small>Find my phone</small></div></div>
      <div class="btn">${ic('bell', 16, 2)}Stop</div></div>
    <div class="sl" id="p-np">Now playing</div>
    ${npCard('p-np1', 'linear-gradient(135deg,#a855f7,#ec4899)', 'Midnight City · M83', 'Spotify · Desk PC', 'Speakers (Realtek(R) Audio)', '1:42', '4:03', 42)}
    ${npCard('p-np2', 'linear-gradient(135deg,#ef4444,#facc15)', 'Hey Jude · The Beatles', 'YouTube Music · This phone', 'Galaxy Buds2 Pro', '2:31', '7:11', 35)}
    <div class="sl">Quick<span class="e">Edit</span></div>
    <div class="qg"><div class="qb">${ic('bell', 20, 2)}Ring<small>Desk PC</small></div><div class="qb">${ic('lock', 20, 2)}Lock all PCs<small>2 PCs online</small></div><div class="qb">${ic('sleep', 20, 2)}Goodnight<small>Scene</small></div></div>
    <div class="sl" id="p-chg">Charging<span class="c"><span style="color:var(--ok)">${ic('battery_charging', 14, 2)}</span>2</span></div>
    ${pcard({ id: 'p-lap', name: 'Laptop', icon: 'laptop', online: true, netIcon: 'wifi', net: 'Wi-Fi · Home · Tailscale · 18 ms', bat: { lvl: 64, charging: true, status: 'Charging · 64 %' }, media: 'Lo-fi beats to code to · Microsoft Edge', actions: [['lock', 'Lock'], ['sleep', 'Sleep'], ['power', 'Shut down']] })}
    ${pcard({ name: 'Galaxy Watch6', icon: 'watch', online: true, netIcon: 'bluetooth', net: 'Pixel 8 · Connected', bat: { lvl: 55, charging: true, status: 'Charging · 55 %' } })}
    <div class="sl">Online<span class="c">2</span></div>
    ${pcard({ name: 'Desk PC', icon: 'pc', online: true, ac: true, netIcon: 'ethernet', net: 'Ethernet · Tailscale · 12 ms', media: 'Midnight City · M83 · Spotify', chips: [{ icon: 'headphones', name: 'WH-1000XM5', v: '70%' }], actions: [['lock', 'Lock'], ['sleep', 'Sleep'], ['power', 'Shut down']] })}
    ${pcard({ name: 'Pixel 8', tag: 'This phone', icon: 'phone', online: true, netIcon: 'wifi', net: 'Wi-Fi · Home · 192.168.1.41', bat: { lvl: 81, status: '81 %' }, chips: [{ icon: 'headphones', name: 'Galaxy Buds2 Pro', v: '70%' }, { icon: 'watch', name: 'Galaxy Watch6', v: '55%', charging: true }] })}
    <div class="sl" id="p-off">Offline<span class="c">2</span></div>
    ${pcard({ id: 'p-old', name: 'Old PC', icon: 'pc', online: false, netIcon: 'wifi_off', net: 'Offline · seen 2 h ago', wake: true })}
    ${pcard({ name: 'Pixel', icon: 'phone', online: false, netIcon: 'wifi_off', net: 'Offline · seen 3 h ago', bat: { lvl: 40, dim: true, status: '40 %' }, actions: [['bell', 'Ring'], ['clipboard', 'Clipboard'], ['upload', 'Send file']] })}
  </div></div>
  <div class="snack" id="p-snack">${ic('check', 18, 2.4)}Wake sent via Wi-Fi + Laptop</div>
  <div class="heads" id="p-heads"><div class="logo">${ic('orbit', 20, 2)}</div><div style="flex:1;min-width:0"><b>slides.pdf</b><small>From Desk PC · 1.2 MB · Downloads/Orbit</small></div><span class="a">now</span></div>
  <div class="nav"><div class="on">${ic('home', 20, 2)}Home</div><div>${ic('send', 20, 2)}Messages</div><div>${ic('call', 20, 2)}Calls</div><div>${ic('settings', 20, 2)}Settings</div></div>
  <div class="viewer" id="p-viewer"><div class="vt">${ic('chevron_left', 20, 2)}<b>Desk PC</b><span class="tag">Control</span></div>
    <div class="desk"><img src="${IMG['screen-0']}"><div class="ring"></div></div>
    <div class="hint">Drag to move · tap to click · pinch to zoom</div>
    <div class="vb"><div>${ic('keyboard', 20, 2)}Keyboard</div><div class="on">${ic('mouse', 20, 2)}Trackpad</div><div>${ic('clipboard', 20, 2)}Paste</div><div>${ic('expand', 20, 2)}Fit</div></div></div>
  <div class="launch" id="p-launch"><div class="date">Mon, Nov 2</div>
    <div class="wdg wq"><div>${ic('bell', 20, 2)}Ring<br>Desk PC</div><div>${ic('lock', 20, 2)}Lock all<br>PCs</div><div>${ic('sleep', 20, 2)}Goodnight</div><div>${ic('leaf', 20, 2)}Power<br>saver</div></div>
    <div class="wdg ws"><div class="h">Orbit <small>4 of 6 online</small>${ic('refresh', 16, 2)}</div>
      ${[['phone', 'Pixel 8', 81, '#fafafa'], ['watch', 'Galaxy Watch6', 55, '#22c55e', 1], ['headphones', 'Galaxy Buds2 Pro', 70, '#fafafa', 1], ['pc', 'Desk PC', -1], ['laptop', 'Laptop', 64, '#22c55e'], ['pc', 'Old PC', -2]]
        .map(([i, n, v, col, sub]) => `<div class="row${sub ? ' sub' : ''}">${ic(i, 15, 2)}<span class="nm">${n}</span><i class="sd${v === -2 ? '' : ' on'}"></i><span class="pct">${v === -1 ? 'AC' : v === -2 ? '' : v + '%'}</span><span class="bb">${v >= 0 ? `<b style="width:${v}%;background:${col}"></b>` : ''}</span></div>`).join('')}
    </div>
    <div class="dock"><i style="background:#22c55e"></i><i style="background:#60a5fa"></i><i style="background:#f59e0b"></i><i style="background:#fafafa"></i></div>
  </div>
</div></div>`);
const pIn = phone.querySelector('.pin'), pEv = phone.querySelector('#p-ev'), pSnack = phone.querySelector('#p-snack');
const pHeads = phone.querySelector('#p-heads'), pViewer = phone.querySelector('#p-viewer'), pLaunch = phone.querySelector('#p-launch');
const pWake = phone.querySelector('#p-old-wake'), pRing = phone.querySelector('.viewer .ring'), pDeskImg = phone.querySelector('.viewer .desk img');
const pPP = phone.querySelector('#p-np1 .pp'), shines = [...phone.querySelectorAll('.shine')];
const PH = [[0, 1388, 1150, 1, 0], [4.1, 1388, 1150, 1, 0], [4.9, 1388, 230, 1, 1], [24.0, 1388, 230, 1, 1], [24.6, 2010, 230, 1, 0],
  [32.55, 2010, 230, 1, 0], [33.2, 1388, 230, 1, 1], [43.5, 1388, 230, 1, 1], [44.15, 1388, 1150, 1, 0],
  [52.0, 570, 1150, 1, 0], [52.65, 570, 228, 1, 1], [55.0, 570, 228, 1, 1], [55.45, 570, 228, 0.92, 0]];
const taps = Array.from({ length: 2 }, () => add('<div class="tap"></div>'));
const waves = Array.from({ length: 3 }, () => add('<div class="wv"></div>'));

// ------------------------------------------------------------------ watch (Wear OS home: Quick pins)
const watch = add(`<div class="watch"><div class="wt">9:41</div><div class="wh">Orbit</div><div class="ws2">4/6 online</div>
  <div class="wg">${[['radar', 'Find phone'], ['lock', 'Lock all PCs'], ['sleep', 'Goodnight'], ['leaf', 'Power saver']].map(([i, l]) => `<div class="wb"><span>${ic(i, 24, 2)}</span>${l}</div>`).join('')}</div></div>`);

// ------------------------------------------------------------------ stage chips / pills
const fileChip = add(`<div class="chip">${ic('file', 20, 2.2)}slides.pdf</div>`);
const fcur = add(`<div class="fcur">${CURSOR_SVG}</div>`);
const clipChip = add(`<div class="chip">${ic('clipboard', 20, 2.2)}Copied on Pixel 8</div>`);
const micPill = add(`<div class="pill"><span class="mi">${ic('mic', 22, 2.2)}</span><span>Your mic → <b>Laptop</b></span><span class="wave">${Array.from({ length: 14 }, () => '<i></i>').join('')}</span><span>Wispr Flow types there</span></div>`);
const waveBars = [...micPill.querySelectorAll('.wave i')];

// ------------------------------------------------------------------ connections graphic
const gL = [470, 600], gR = [1450, 600];
const LANES = [
  { icon: 'shield', name: 'Tailscale', sub: 'Anywhere · end-to-end encrypted', via: 330, at: 44.4 },
  { icon: 'wifi', name: 'Home network', sub: 'TLS 1.3 · key pinned at pairing', via: 600, at: 45.4 },
  { icon: 'bluetooth', name: 'Bluetooth', sub: 'Nearby · no internet needed', via: 870, at: 46.4 },
];
const laneSvg = add(`<svg class="links" width="${W}" height="${H}">${LANES.map(l => `<path d="M${gL[0] + 90} ${gL[1]} Q 960 ${l.via * 2 - gL[1]} ${gR[0] - 90} ${gR[1]}"/>`).join('')}</svg>`);
const lanePaths = [...laneSvg.querySelectorAll('path')];
const gPhone = add(`<div class="gtile"><div class="tile">${ic('phone', 64, 1.6)}</div><div class="nm">Pixel 8</div></div>`);
const gPc = add(`<div class="gtile"><div class="tile">${ic('pc', 64, 1.6)}</div><div class="nm">Desk PC</div></div>`);
LANES.forEach(l => {
  l.el = add(`<div class="lane"><span class="li">${ic(l.icon, 24, 2)}</span><span><b>${l.name}</b><small>${l.sub}</small></span></div>`);
  l.pk = [0, 1].map(() => add('<div class="pk"></div>'));
});

// ------------------------------------------------------------------ security / updates graphic
const UPD = [{ name: 'Desk PC', icon: 'pc', x: 560 }, { name: 'Laptop', icon: 'laptop', x: 960 }, { name: 'Pixel 8', icon: 'phone', x: 1360 }];
const updY = 520;
const updSvg = add(`<svg class="links" width="${W}" height="${H}"><line x1="${UPD[0].x}" y1="${updY}" x2="${UPD[2].x}" y2="${updY}"/></svg>`);
UPD.forEach(u => {
  u.el = add(`<div class="gtile"><div class="tile">${ic(u.icon, 60, 1.6)}</div><div class="nm">${u.name}</div></div>`);
  u.badge = add(`<div class="badge">${ic('check', 16, 2.6)}2.6</div>`);
});
const updChip = add(`<div class="chip upchip">${ic('shield', 20, 2.2)}Orbit 2.6 · signed</div>`);
const FACTS = [['users', 'Only your own Tailscale login'], ['key', 'Each device pairs with its own key'], ['shield', 'Only signed releases install']]
  .map(([i, t], k) => ({ el: add(`<div class="fact"><span>${ic(i, 22, 2)}</span>${t}</div>`), at: 49.5 + k * 0.45 }));

// ------------------------------------------------------------------ outro
const outro = add(`<div class="outro"><div style="display:flex;justify-content:center;margin-bottom:34px"><div class="hub" style="position:static">${ic('orbit', 76, 1.6)}</div></div>
  <h1>Orbit 2.6</h1><h2>Every device. One place.</h2>
  <div class="inst">Install:<span>${ic('pc', 26, 2)}Orbit.exe</span>·<span>${ic('phone', 26, 2)}Orbit-phone.apk</span></div></div>`);
const black = add('<div class="black"></div>');

// scene-change whooshes + the phone ringing
[4.4, 12.4, 16.0, 19.6, 24.4, 27.6, 30.0, 32.6, 38.8, 43.8, 49.0, 52.1, 55.3].forEach(t => sfx('whoosh', t));
sfx('ring', 14.9); sfx('tap', 11.0); sfx('chime', 11.1); sfx('tap', 23.0); sfx('tap', 41.15); sfx('chime', 41.6); sfx('chime', 43.0);
sfx('pop', 0.9); sfx('hit', 1.5); sfx('logo', 55.35);
LANES.forEach(l => sfx('chime', l.at + 0.2));
[50.25, 51.3].forEach(t => sfx('chime', t));

// ------------------------------------------------------------------ render
function shotState(t) {
  let i = 0;
  while (i + 1 < SHOTS.length && SHOTS[i + 1][0] <= t) i++;
  const [a, name, fade, slide = 0] = SHOTS[i];
  const q = fade ? clamp((t - a) / fade) : 1;
  return { cur: name, prev: i > 0 ? SHOTS[i - 1][1] : null, q: ease.io(q), slide };
}

window.render = t => {
  dots.forEach(d => { d.e.style.transform = `translate(${d.x}px,${(d.y - t * d.v + H * 4) % H}px)`; d.e.style.opacity = 0.1 + 0.1 * Math.sin(t * 0.7 + d.x); });
  glow.style.opacity = 1 - 0.4 * win(t, 4.6, 43.8, 0.6);

  // ---------------- intro (0–4.6)
  const gather = p(t, 0.9, 1.2, ease.io), collapse = p(t, 3.9, 0.6, ease.io);
  const hubIn = p(t, 0.85, 0.6, ease.back);
  DEV.forEach((d, i) => {
    const r = d.a * Math.PI / 180, rx = CX + Math.cos(r) * RX, ry = CY + Math.sin(r) * RY;
    const appear = p(t, 0.1 + i * 0.12, 0.45, ease.back);
    let x = lerp(d.sc[0], rx, gather), y = lerp(d.sc[1], ry, gather);
    x = lerp(x, CX, collapse); y = lerp(y, CY, collapse);
    d.x = x; d.y = y;
    put(d.el, { x: x - 75, y: y - 62, s: appear * (1 - collapse * 0.6), o: clamp(appear) * (1 - p(t, 4.1, 0.35)) });
  });
  introLines.forEach((l, i) => {
    const d = DEV[i], q = p(t, 1.7 + i * 0.06, 0.5);
    l.setAttribute('x1', CX); l.setAttribute('y1', CY); l.setAttribute('x2', lerp(CX, d.x, q)); l.setAttribute('y2', lerp(CY, d.y, q));
  });
  introLinks.style.opacity = 0.8 * (1 - collapse);
  put(hub, { x: CX - 75, y: CY - 75, s: hubIn * (1 - collapse * 0.5), o: clamp(hubIn) * (1 - p(t, 4.05, 0.4)) });
  const tq = p(t, 1.9, 0.6, ease.out);
  put(title, { y: 660 + lerp(24, 0, tq), o: tq * (1 - p(t, 3.95, 0.4)) });

  // ---------------- PC window
  const [wx, wy, ws, wo] = kf(WIN, t);
  const pcOn = wo > 0.001 && t < 44.4;
  pc.style.display = pcOn ? '' : 'none';
  if (pcOn) {
    put(pc, { x: wx, y: wy, s: ws, o: wo });
    const st = shotState(t);
    const scroll = kf(SCROLL, t)[0];
    for (const [n, img] of Object.entries(shots)) {
      const full = n.startsWith('devfull');
      let o = 0, dy = 0;
      if (n === st.cur) { o = st.prev ? st.q : 1; dy = st.slide * (1 - st.q); }
      else if (n === st.prev) { o = 1; dy = -st.slide * st.q; }
      img.style.opacity = o;
      img.style.zIndex = n === st.cur ? 2 : 1;
      img.style.transform = `translateY(${(full ? -scroll : 0) + dy}px)`;
    }
    const fullVisible = st.cur.startsWith('devfull') || (st.prev || '').startsWith('devfull') && st.q < 1;
    hdr.style.opacity = fullVisible && scroll > 0 ? (st.cur.startsWith('devfull') ? 1 : 1 - st.q) : 0;
    hdr.style.zIndex = 3;
    // camera
    let [z, cx, cy] = kf(CAM, t);
    cx = clamp(cx, VW / (2 * z), VW - VW / (2 * z)); cy = clamp(cy, VH / (2 * z), VH - VH / (2 * z));
    cam.style.transform = `translate(${VW / 2 - cx * z}px,${VH / 2 - cy * z}px) scale(${z})`;
    // highlights
    hls.forEach(h => { h.style.opacity = 0; });
    HL.forEach(([a, b, k, page, slot]) => {
      if (t < a - 0.1 || t > b + 0.1 || !BOX[k]) return;
      const bx = BOX[k], h = hls[slot], pad = 6;
      const yy = bx.y - (page ? scroll : 0);
      Object.assign(h.style, { left: bx.x - pad + 'px', top: yy - pad + 'px', width: bx.w + pad * 2 + 'px', height: bx.h + pad * 2 + 'px' });
      h.style.opacity = win(t, a, b, 0.25) * (0.75 + 0.25 * Math.sin((t - a) * 6));
      h.style.zIndex = 4;
    });
    // cursor
    const [ux, uy] = kf(CUR, t);
    const onC = CUR_ON.some(([a, b]) => t > a && t < b) ? CUR_ON.reduce((m, [a, b]) => Math.max(m, win(t, a, b, 0.2)), 0) : 0;
    const press = CLICKS.some(c => t > c - 0.05 && t < c + 0.1) ? 0.85 : 1;
    cur.style.transform = `translate(${ux - 3}px,${uy - 2}px) scale(${press / z * 1.15})`;
    cur.style.transformOrigin = '3px 2px';
    cur.style.opacity = onC;
    const lc = CLICKS.filter(c => t >= c && t < c + 0.5).at(-1);
    if (lc != null) { const q = (t - lc) / 0.5; rip.style.transform = `translate(${ux - 20}px,${uy - 20}px) scale(${(0.6 + q * 1.2) / z})`; rip.style.opacity = (1 - q) * onC; }
    else rip.style.opacity = 0;
    if (BOX.dropPixel) { const [dx, dy] = C('dropPixel'); dropMark.style.left = dx + 'px'; dropMark.style.top = dy + 'px'; }
  }

  // ---------------- phone
  const [px, py, ps, po] = kf(PH, t);
  phone.style.display = po > 0.001 ? '' : 'none';
  if (po > 0.001) {
    put(phone, { x: px, y: py, s: ps, o: po });
    const evH = 112 * p(t, 14.85, 0.35, ease.out) * (1 - p(t, 16.7, 0.35, ease.io));
    pEv.style.height = evH + 'px'; pEv.style.padding = evH < 1 ? '0 14px' : ''; pEv.style.borderWidth = evH < 1 ? '0' : '';
    pEv.style.marginBottom = evH < 1 ? '-8px' : '0';
    pEv.style.opacity = clamp(evH / 60);
    const top = id => phone.querySelector(id).offsetTop - 4;
    const maxS = pIn.offsetHeight - phone.querySelector('.plist').offsetHeight;
    const PS = [[0, top('#p-chg')], [8.35, top('#p-chg')], [9.05, Math.min(maxS, top('#p-off'))], [12.4, Math.min(maxS, top('#p-off'))], [13.0, 0]];
    pIn.style.transform = `translateY(${-kf(PS, t)[0]}px)`;
    shines.forEach(s => { s.style.left = `${((t * 0.62) % 1.4 - 0.4) * 100 - 25}%`; });
    // wake from the phone
    const woke = t > 11.0 && t < 13.5;
    pWake.classList.toggle('done', woke);
    pWake.querySelector('.wi').innerHTML = woke ? ic('check', 18, 2.4) : ic('wake', 18, 2);
    pSnack.style.opacity = win(t, 11.1, 12.5, 0.2);
    // play/pause tapped on the Desk PC player
    const paused = t > 23.0 && t < 26;
    if (pPP._p !== paused) { pPP.innerHTML = ic(paused ? 'play' : 'pause', 20, 2); pPP._p = paused; }
    // received file
    const hq = win(t, 41.6, 43.4, 0.3);
    pHeads.style.opacity = hq; pHeads.style.transform = `translateY(${lerp(-30, 0, p(t, 41.6, 0.3))}px)`;
    // screen viewer
    pViewer.style.opacity = win(t, 32.6, 38.75, 0.25);
    const vq = clamp((t - 33.0) / 5.5);
    pRing.style.transform = `translate(${150 + Math.sin(vq * 5) * 90 + vq * 40}px,${90 + Math.cos(vq * 4) * 45}px)`;
    pDeskImg.style.top = `${-88 * 360 / 1040}px`;
    // launcher + widgets
    pLaunch.style.opacity = p(t, 51.8, 0.3);
  }
  // phone taps (stage coords from the live layout)
  const TAPS = [[11.0, pWake], [23.0, pPP]];
  taps.forEach((e, i) => {
    const [a, target] = TAPS[i];
    const q = (t - a + 0.15) / 0.6;
    if (q < 0 || q > 1 || po < 0.5) { e.style.opacity = 0; return; }
    const [x, y] = center(target);
    put(e, { x: x - 28, y: y - 28, s: 0.7 + q * 0.6, o: (1 - q) });
  });
  // ringing ripples around the phone
  waves.forEach((w, i) => {
    const ringing = t > 14.9 && t < 16.6 && po > 0.5;
    const q = ((t / 1.0) + i / 3) % 1;
    put(w, { x: px + 192 - 100, y: py + 402 - 100, s: lerp(1.4, 3.2, q), o: ringing ? (1 - q) * 0.55 : 0 });
  });
  if (t > 14.9 && t < 16.4) phone.style.transform += ` rotate(${Math.sin((t - 14.9) * 38) * 1.6}deg)`;

  // ---------------- stage chips: file drop, clipboard, mic pill
  {
    const a = 39.3, hover = 40.3, drop = 41.15;
    let tx = 700, ty = 600;
    if (pcOn) [tx, ty] = center(dropMark);
    const q = p(t, a, hover - a, ease.io);
    const x = lerp(-60, tx, q), y = lerp(760, ty, q) - Math.sin(q * Math.PI) * 60;
    const out = p(t, drop, 0.3, ease.io);
    put(fileChip, { x: x - 80 + 10, y: y - 25 + 34, s: lerp(1, 0.4, out), o: t > a && t < drop + 0.3 ? 1 - out : 0 });
    put(fcur, { x: x - 3, y: y - 2, o: t > a - 0.2 && t < drop + 0.6 ? win(t, a - 0.2, drop + 0.6, 0.2) : 0 });
    const cq = p(t, 42.2, 0.8, ease.io);
    const ox = 1580, oy = 520, dx = 820, dy = 560;
    put(clipChip, { x: lerp(ox, dx, cq) - 120, y: lerp(oy, dy, cq) - 25 - Math.sin(cq * Math.PI) * 70, s: lerp(0.7, 1, p(t, 42.2, 0.25, ease.back)), o: win(t, 42.2, 43.5, 0.2) });
  }
  put(micPill, { x: 150 + 520 - 360, y: 940 + lerp(20, 0, p(t, 36.0, 0.35)), o: win(t, 36.0, 38.65, 0.3) });
  waveBars.forEach((b, i) => { b.style.height = `${6 + 22 * Math.abs(Math.sin(t * 9 + i * 0.8) * Math.sin(t * 3.3 + i * 1.7))}px`; });

  // ---------------- connections (43.8–49)
  const gOn = win(t, 44.0, 49.0, 0.4);
  put(gPhone, { x: gL[0] - 100, y: gL[1] - 90 + lerp(30, 0, p(t, 44.0, 0.4)), o: gOn });
  put(gPc, { x: gR[0] - 100, y: gR[1] - 90 + lerp(30, 0, p(t, 44.0, 0.4)), o: gOn });
  laneSvg.style.opacity = gOn;
  LANES.forEach((l, i) => {
    const lq = p(t, l.at, 0.45);
    const path = lanePaths[i], len = path.getTotalLength();
    path.style.strokeDasharray = `2 9`;
    path.style.opacity = lq;
    path.style.stroke = t > l.at ? '#a5b4fc' : '#3f3f46';
    const mid = path.getPointAtLength(len / 2);
    put(l.el, { x: mid.x - 190, y: mid.y - (i === 1 ? 46 : i === 0 ? 70 : 20) + lerp(16, 0, lq), o: lq * gOn });
    l.el.style.width = '380px';
    l.pk.forEach((k, j) => {
      const q = ((t - l.at) / 1.6 + j * 0.5) % 1;
      const pt = path.getPointAtLength(len * q);
      put(k, { x: pt.x - 8, y: pt.y - 8, o: t > l.at ? gOn * Math.sin(q * Math.PI) : 0 });
    });
  });

  // ---------------- security + updates (49–52.3)
  const uOn = win(t, 49.1, 52.2, 0.35);
  updSvg.style.opacity = uOn * 0.9;
  UPD.forEach((u, i) => {
    put(u.el, { x: u.x - 100, y: updY - 90 + lerp(30, 0, p(t, 49.1 + i * 0.08, 0.4)), o: uOn });
    const got = [49.55, 50.25, 51.3][i];
    put(u.badge, { x: u.x + 30, y: updY - 108, s: p(t, got, 0.3, ease.back), o: t > got ? uOn : 0 });
  });
  {
    const hop = t < 50.65 ? p(t, 49.55, 0.7, ease.io) : 1 + p(t, 50.6, 0.7, ease.io);
    const x = hop <= 1 ? lerp(UPD[0].x, UPD[1].x, hop) : lerp(UPD[1].x, UPD[2].x, hop - 1);
    const arc = Math.sin((hop % 1 || (hop >= 1 && t > 51.3 ? 0 : 0)) * Math.PI) * 70;
    put(updChip, { x: x - 125, y: updY - 200 - arc, o: uOn * p(t, 49.4, 0.25) });
  }
  FACTS.forEach((f, i) => put(f.el, { x: 960 - 230, y: 760 + i * 62 + lerp(14, 0, p(t, f.at, 0.35)), o: p(t, f.at, 0.35) * uOn }));

  // ---------------- watch (52.2–55.4)
  const wq = p(t, 52.35, 0.6, ease.back);
  put(watch, { x: 1110, y: 400 + lerp(60, 0, clamp(wq)), s: lerp(0.9, 1, clamp(wq)), o: clamp(wq) * (1 - p(t, 55.0, 0.45)) });

  // ---------------- captions
  const c = CAPS.find(([a, b]) => t >= a && t < b);
  if (c) {
    if (capH.textContent !== c[2]) { capH.textContent = c[2]; capP.textContent = c[3]; }
    const q = p(t, c[0], 0.35, ease.out), out = p(t, c[1] - 0.22, 0.22);
    put(cap, { y: lerp(14, 0, q), o: clamp(q) * (1 - out) });
  } else put(cap, { o: 0 });

  // ---------------- outro
  const oq = p(t, 55.3, 0.8, ease.out);
  put(outro, { y: 250 + lerp(40, 0, oq), o: oq });
  black.style.opacity = p(t, DURATION - 0.6, 0.6);
};
window.DURATION = DURATION;
window.SFX = SFX.sort((a, b) => a[1] - b[1]);
window.render(0);
