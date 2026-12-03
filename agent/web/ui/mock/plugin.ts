// SPDX-License-Identifier: GPL-3.0-or-later
// Dev-only mock agent for `npm run dev`: serves the demo data of the Go agent's --demo mode (registry/demo.go,
// server/demo.go) and a live /api/events stream, so the UI can be designed without Orbit.exe. Never built.
// ?ring=1 on the page URL rings Pixel 8 after 3 s (GET /api/demo/ring does the same).
import type { Plugin } from 'vite';
import type { IncomingMessage, ServerResponse } from 'node:http';
import { vaultMock } from './vault.ts'; // docs/NOTES.md 3
import { agentMock } from './agentmsg.ts'; // docs/NOTES.md 6
import { demo, setupMock, type Dev } from './demo.ts';

export function orbitMock(): Plugin {
  const st = demo();
  const subs = new Set<ServerResponse>();
  const send = (res: ServerResponse, type: string, data: unknown) => res.write(`event: ${type}\ndata: ${JSON.stringify(data)}\n\n`);
  const publish = (type: string, data: unknown) => { for (const r of subs) send(r, type, data); };
  const devices = () => ({ self: st.selfId, devices: st.devices.filter((d) => !d.hidden), time: new Date().toISOString() });
  const pubDevices = () => publish('devices', devices());
  const vm = vaultMock(publish); // Orbit Notes (docs/NOTES.md 3)
  const am = agentMock(publish); // agent messages (docs/NOTES.md 6)
  const setup = setupMock(st, () => pubDevices());
  const find = (id: string) => st.devices.find((d) => d.id === id);
  // camera viewers (PROTOCOL 29.3) per phone; camRec = one 20.6 record ("OV" · type · flags · u32 length · payload)
  const camSubs = new Map<string, Set<ServerResponse>>();
  const camRec = (type: number, payload: Buffer) => { const h = Buffer.from([79, 86, type, 0, 0, 0, 0, 0]); h.writeUInt32BE(payload.length, 4); return Buffer.concat([h, payload]); };

  // a little life: battery drifts, media position resamples
  setInterval(() => {
    const lap = find('5e6f7a8b9c0d1e2f');
    if (lap?.battery) lap.battery.level = Math.min(100, lap.battery.level + 1);
    pubDevices();
  }, 15000).unref();

  function act(d: Dev, a: string, body: any) {
    const id = body.actionId || Math.random().toString(16).slice(2);
    publish('action', { actionId: id, device: d.id, action: a, state: 'pending' });
    let msg = `${d.name} · ${a}`, undoUntil: string | undefined;
    setTimeout(() => {
      if (a === 'wake') { setTimeout(() => { d.online = true; d.lastSeen = undefined; pubDevices(); }, 1600); msg = 'Magic packet sent'; }
      if (a === 'keep_awake_on' || a === 'keep_awake_off') d.keepAwake = a === 'keep_awake_on';
      if (a === 'volume_set') d.volume = { level: Number(body.value) || 0, muted: false };
      if (a === 'mute_on' || a === 'mute_off') d.volume = { level: d.volume?.level ?? 0, muted: a === 'mute_on' };
      if (a === 'shutdown' || a === 'restart') {
        const at = Date.now() + (body.delaySec || 10) * 1000;
        undoUntil = new Date(at).toISOString();
        d.pending = { action: a, at: undoUntil };
        st.timers[d.id] = setTimeout(() => { if (a === 'shutdown') { d.online = false; d.lastSeen = new Date().toISOString(); } d.pending = undefined; pubDevices(); }, at - Date.now());
        msg = `${d.name} ${a === 'shutdown' ? 'shuts down' : 'restarts'} in ${body.delaySec || 10} s`;
      }
      if (a === 'cancel') { clearTimeout(st.timers[d.id]); d.pending = undefined; msg = `Cancelled on ${d.name}`; }
      const fail = a === 'screen_off' && d.id !== st.selfId;
      publish('action', fail ? { actionId: id, device: d.id, action: a, state: 'failed', error: `${d.name} didn't answer` }
        : { actionId: id, device: d.id, action: a, state: 'done', message: msg, undoUntil });
      pubDevices();
    }, a === 'wake' ? 900 : 600);
    return { ok: true, action: a, message: msg };
  }

  function ring(name = 'Mom', number = '+91 98450 12345') {
    setTimeout(() => {
      st.call = { phoneId: 'android-3f2a9c71d0e4b5a6', phoneName: 'Pixel 8', callId: 'c1', name, number, incoming: true, state: 'ringing', since: new Date().toISOString() };
      publish('call', st.call);
    }, 3000);
  }

  function json(res: ServerResponse, code: number, v: unknown) {
    res.statusCode = code;
    res.setHeader('Content-Type', 'application/json');
    res.end(JSON.stringify(v));
  }
  const body = (req: IncomingMessage) => new Promise<any>((ok) => { let s = ''; req.on('data', (c) => (s += c)); req.on('end', () => { try { ok(JSON.parse(s || '{}')); } catch { ok({}); } }); });

  return {
    name: 'orbit-mock',
    apply: 'serve',
    transformIndexHtml(html) {
      const boot = Buffer.from(JSON.stringify({ id: st.selfId, port: 17800, version: '3.0.0-dev' })).toString('base64');
      // the dev server injects <style> tags: drop the CSP meta here only (the build keeps it)
      return html.replace('__ORBIT_BOOT__', boot).replace(/<meta http-equiv="Content-Security-Policy"[^>]*>/, '');
    },
    configureServer(server) {
      server.middlewares.use(async (req, res, next) => {
        const url = new URL(req.url || '/', 'http://x'), p = url.pathname, m = req.method || 'GET';
        if (!p.startsWith('/api/')) return next();
        if (p === '/api/events') {
          res.writeHead(200, { 'Content-Type': 'text/event-stream', 'Cache-Control': 'no-store' });
          send(res, 'hello', { agentLink: am.link(), devices: devices().devices, self: st.selfId, calls: st.call ? [st.call] : [], config: { labs: st.config.labs, modules: st.config.modules, ...(st.config.lanPrompt ? { lanPrompt: true } : {}) }, now: new Date().toISOString() });
          subs.add(res);
          const ka = setInterval(() => res.write(': keep-alive\n\n'), 20000);
          req.on('close', () => { subs.delete(res); clearInterval(ka); });
          return;
        }
        if (p === '/api/vault/upload' || p === '/api/vault/import') { await vm(p, m, url, {}, req, res); return; } // raw bytes, not JSON
        const b = m === 'GET' || m === 'DELETE' ? {} : await body(req);
        if (await vm(p, m, url, b, req, res)) return; // Orbit Notes
        if (am(p, m, b, res)) return; // agent messages
        { const r = await setup(p, m, b); if (r) return json(res, r[0], r[1]); } // first-run setup (docs/ONBOARDING.md)
        if (p === '/api/status') return json(res, 200, { id: st.selfId, name: 'Desk PC', version: '3.0.0-dev' });
        if (p === '/api/app/session') return json(res, 200, { ok: true, locked: false });
        if (p === '/api/app/intent') return json(res, 200, { open: url.searchParams.get('open') || '' });
        if (p.startsWith('/api/app/')) return json(res, 200, { ok: true });
        if (p === '/api/devices') return json(res, 200, url.searchParams.get('all') ? { ...devices(), devices: st.devices } : devices());
        if (p === '/api/config' && m === 'GET') return json(res, 200, st.config);
        if (p === '/api/config' && m === 'PUT') { Object.assign(st.config, b); publish('config', { labs: st.config.labs, modules: st.config.modules }); return json(res, 200, st.config); }
        if (p === '/api/scenes' && m === 'GET') return json(res, 200, { scenes: st.scenes });
        if (p === '/api/scenes' && m === 'PUT') { st.scenes = (b.scenes || []).map((s: any, i: number) => ({ ...s, id: s.id || `s:${Date.now().toString(16)}${i}` })); return json(res, 200, { scenes: st.scenes }); }
        if (/^\/api\/scenes\/[^/]+\/run$/.test(p)) return json(res, 200, { ok: true, message: 'Shortcut done', results: [] });
        if (p === '/api/notifications' && m === 'GET') return json(res, 200, { items: st.notifs });
        if (p === '/api/notifications' && m === 'DELETE') { st.notifs = []; return json(res, 200, { ok: true }); }
        if (p.startsWith('/api/notifications/') && m === 'DELETE') { st.notifs = st.notifs.filter((n) => n.id !== decodeURIComponent(p.split('/').pop()!)); return json(res, 200, { ok: true }); }
        if (p.startsWith('/api/notifications')) return json(res, 200, { ok: true });
        if (p.startsWith('/api/sms/')) return json(res, 200, m === 'GET' ? { threads: st.sms, syncedAt: new Date().toISOString() } : { ok: true, message: 'Sending…' });
        if (p.startsWith('/api/contacts/')) {
          const q = (url.searchParams.get('q') || '').toLowerCase();
          return json(res, 200, { contacts: st.contacts.filter((c) => c.name.toLowerCase().includes(q)), recents: [] });
        }
        if (p === '/api/calls') return json(res, 200, { calls: st.call ? [st.call] : [] });
        if (p === '/api/demo/ring') { ring(); return json(res, 200, { ok: true }); }
        const cm = /^\/api\/calls\/([^/]+)\/(\w+)$/.exec(p);
        if (cm) {
          const c = st.call, a = cm[2];
          if (a === 'decline' || a === 'hangup') { if (c) { publish('call', { ...c, state: 'ended' }); st.call = null; } return json(res, 200, { ok: true, message: 'Call ended' }); }
          if (a === 'answer' && c) {
            c.state = 'answering'; publish('call', c);
            setTimeout(() => { if (st.call === c) { Object.assign(c, { state: 'active', since: new Date().toISOString() }); publish('call', c); } }, 700);
            return json(res, 200, { ok: true, message: 'Answering on Pixel 8' });
          }
          if (a === 'dial') { st.call = { phoneId: cm[1], phoneName: 'Pixel 8', callId: 'c2', number: b.number, name: '', incoming: false, state: 'active', since: new Date().toISOString() }; publish('call', st.call); return json(res, 200, { ok: true, message: `Calling ${b.number} on Pixel 8` }); }
          return json(res, 409, { error: 'No call on Pixel 8' });
        }
        if (p === '/api/paired' && m === 'GET') return json(res, 200, { devices: st.paired, max: 32, perms: st.permNames });
        const pm = /^\/api\/paired\/([^/]+)$/.exec(p);
        if (pm && m === 'PATCH') { // one permission at a time (Settings → Permissions) keeps the rest
          const x = st.paired.find((q) => q.id === decodeURIComponent(pm[1]));
          if (!x) return json(res, 404, { error: 'unknown device' });
          if (b.name) x.name = b.name;
          if (b.perms) { x.perms = { ...x.perms, ...b.perms }; delete (x as { trust?: string }).trust; }
          return json(res, 200, x);
        }
        // this computer's OS privacy permissions (macOS); the mock shows one missing
        if (p === '/api/os/perms') return json(res, 200, { perms: process.env.ORBIT_MOCK_MAC ? [
          { id: 'accessibility', label: 'Accessibility', why: 'Lock this Mac exactly and control it from your other devices', granted: true },
          { id: 'screen', label: 'Screen & System Audio Recording', why: 'View this Mac’s screen and take screenshots from your other devices', granted: false },
        ] : [] });
        if (/^\/api\/os\/perms\/[^/]+\/open$/.test(p)) return json(res, 200, { ok: true });
        if (pm && m === 'DELETE') { st.paired = st.paired.filter((q) => q.id !== decodeURIComponent(pm[1])); return json(res, 200, { ok: true }); }
        if (p === '/api/pair/code' && m === 'POST') return json(res, 200, { code: 'K7Q2M9XD', display: 'K7Q2-M9XD', expiresAt: new Date(Date.now() + 300000).toISOString(), qr: '' });
        if (p === '/api/pair/agents') return json(res, 200, { agents: [] });
        if (p === '/api/connections/lan/allow') { st.config.lanPrompt = false; publish('config', { labs: st.config.labs, modules: st.config.modules }); return json(res, 200, { ok: true }); }
        if (p === '/api/connections') return json(res, 200, { tailscale: { active: true, ip: '100.64.100.16' }, lan: { active: false } });
        if (p === '/api/update/state') return json(res, 200, { state: 'idle', enabled: true, checkedAt: new Date(Date.now() - 3600e3).toISOString() });
        if (p === '/api/action' || /^\/api\/devices\/[^/]+\/action$/.test(p)) {
          const id = p === '/api/action' ? st.selfId : decodeURIComponent(p.split('/')[3]);
          const d = find(id);
          if (!d) return json(res, 404, { error: 'unknown device' });
          return json(res, 200, act(d, b.action, b));
        }
        const mm = /^\/api\/(?:devices\/([^/]+)\/)?media$/.exec(p);
        if (mm) {
          const d = find(mm[1] ? decodeURIComponent(mm[1]) : st.selfId);
          if (d?.media) {
            const md = d.media, nowIso = new Date().toISOString(), pos = md.positionMs + (md.state === 'playing' ? Date.now() - Date.parse(md.at) : 0);
            if (b.action === 'play_pause') Object.assign(md, { state: md.state === 'playing' ? 'paused' : 'playing', positionMs: pos, at: nowIso });
            if (b.action === 'seek') Object.assign(md, { positionMs: b.positionMs, at: nowIso });
            if (b.action === 'next' || b.action === 'previous') Object.assign(md, { positionMs: 0, at: nowIso });
            setTimeout(pubDevices, 400);
          }
          return json(res, 200, { ok: true });
        }
        if (/\/audio\/outputs$/.test(p)) return json(res, 200, { outputs: [{ id: 'a', name: 'Speakers (Realtek(R) Audio)', default: true }, { id: 'b', name: 'WH-1000XM5' }] });
        const dm = /^\/api\/devices\/([^/]+)$/.exec(p);
        if (dm && m === 'PATCH') {
          const d = find(decodeURIComponent(dm[1]));
          if (d) { if (b.name) d.name = b.name; if (typeof b.hidden === 'boolean') d.hidden = b.hidden; if ('wake' in b) d.wake = b.wake || undefined; pubDevices(); }
          return json(res, 200, d || {});
        }
        if (p === '/api/clipboard' || p === '/api/msg' || p === '/api/files') return json(res, 200, { ok: true, fileId: 'f1' });
        // phone ↔ PC media (PROTOCOL 29.3): start → waiting → on after 2.5 s (Q never answers: the ticket runs out)
        const lk = /^\/api\/devices\/([^/]+)\/link(?:\/(\w+))?$/.exec(p);
        if (lk) {
          const d = find(decodeURIComponent(lk[1]));
          if (!d || (d.kind !== 'phone' && d.kind !== 'tablet') || d.source !== 'report') return json(res, 404, { error: 'not a paired phone' });
          const links = (st.links[d.id] ||= {});
          if (m === 'GET') return json(res, 200, { ...st.link, links });
          if (m === 'DELETE' && lk[2]) { links[lk[2]] = { on: false, waiting: false }; camSubs.get(d.id)?.forEach((r) => r.end()); return json(res, 200, { ok: true }); }
          const k = String(b.kind || '');
          if (!['mic', 'listen', 'speakers', 'camera'].includes(k)) return json(res, 400, { error: 'unknown kind' });
          if (b.op === 'start') {
            if (k === 'mic' && !st.link.cable) return json(res, 409, { error: 'Install VB-CABLE on Desk PC (free, vb-audio.com/Cable), then pick “CABLE Output” as the microphone in your call app' });
            links[k] = { on: false, waiting: true, ...(k === 'listen' && b.low ? { low: true } : {}) };
            if (d.online) setTimeout(() => { if (links[k]?.waiting) links[k] = { ...links[k], on: true, waiting: false, since: new Date().toISOString() }; }, 2500);
            else setTimeout(() => { if (links[k]?.waiting) links[k] = { on: false, waiting: false }; }, 12000);
            return json(res, 200, { ok: true, waiting: true });
          }
          if (k === 'camera' && (b.op === 'switch' || b.op === 'torch')) {
            if (!links.camera?.on) return json(res, 409, { error: 'The camera isn’t on' });
            setTimeout(() => {
              if (b.op === 'switch') Object.assign(st.camera, { facing: b.facing === 'front' ? 'front' : 'back', rotation: b.facing === 'front' ? 270 : 90, torch: false, torchAvailable: b.facing !== 'front' });
              else st.camera.torch = !!b.on;
              camSubs.get(d.id)?.forEach((r) => r.write(camRec(1, Buffer.from(JSON.stringify(st.camera)))));
            }, 500);
            return json(res, 200, { ok: true });
          }
          return json(res, 400, { error: 'unknown op' });
        }
        // a phone's photos (PROTOCOL 45): 230 made-up photos and videos, a coloured SVG each
        const ph = /^\/api\/devices\/([^/]+)\/photos(?:\/(delete|[iv]\d+))?(?:\/(thumb|save))?$/.exec(p);
        if (ph) {
          const d = find(decodeURIComponent(ph[1]));
          if (!d || (d.kind !== 'phone' && d.kind !== 'tablet') || d.source !== 'report') return json(res, 404, { error: 'not a paired phone' });
          if (!d.online) return setTimeout(() => json(res, 504, { error: `${d.name} didn't answer. Check that it's online and that Orbit on it is up to date.` }), 1500);
          const all = (st.photos ||= Array.from({ length: 230 }, (_, i) => {
            const video = i % 9 === 4, shot = i % 5 === 2;
            return { id: `${video ? 'v' : 'i'}${1000 - i}`, name: video ? `VID_${1000 - i}.mp4` : shot ? `Screenshot_${1000 - i}.png` : `PXL_${1000 - i}.jpg`,
              mime: video ? 'video/mp4' : shot ? 'image/png' : 'image/jpeg', w: shot ? 1080 : 4032, h: shot ? 2400 : 3024, size: 1_000_000 + i * 37_000,
              taken: new Date(Date.now() - i * 5.3 * 3600_000).toISOString(), video, durMs: video ? 4000 + i * 900 : undefined,
              album: video || !shot ? 'Camera' : 'Screenshots', hasThumb: true };
          }));
          const svg = (id: string, big: boolean) => {
            const n = Number(id.slice(1)), hue = (n * 47) % 360;
            return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${big ? '800 600' : '100 100'}"><defs><linearGradient id="g" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="hsl(${hue},70%,62%)"/><stop offset="1" stop-color="hsl(${(hue + 60) % 360},60%,32%)"/></linearGradient></defs><rect width="100%" height="100%" fill="url(#g)"/><text x="50%" y="55%" text-anchor="middle" font-family="sans-serif" font-size="${big ? 64 : 16}" fill="#fff8">${id}</text></svg>`;
          };
          if (ph[2] === 'delete') {
            const ids: string[] = Array.isArray(b.ids) ? b.ids : [];
            return setTimeout(() => { st.photos = all.filter((x: any) => !ids.includes(x.id)); json(res, 200, { deleted: ids }); }, 2500);
          }
          if (ph[2] && ph[3] === 'save') return setTimeout(() => json(res, 200, { ok: true, name: all.find((x: any) => x.id === ph[2])?.name || 'photo.jpg', path: 'C:/Users/me/Downloads/Orbit/x' }), 700);
          if (ph[2]) {
            res.writeHead(200, { 'Content-Type': 'image/svg+xml', 'Cache-Control': 'private, max-age=600' });
            return setTimeout(() => res.end(svg(ph[2], !ph[3])), ph[3] ? 0 : 600);
          }
          const q = new URL(req.url || '', 'http://x').searchParams, f = q.get('filter') || 'all', lim = Number(q.get('limit')) || 60;
          const list = all.filter((x: any) => f === 'all' || (f === 'videos' ? x.video : f === 'screenshots' ? x.album === 'Screenshots' : x.album === 'Camera'));
          const before = q.get('before'), start = before ? list.findIndex((x: any) => x.id === before) + 1 : 0;
          const page = list.slice(start, start + lim);
          return setTimeout(() => json(res, 200, { items: page, next: start + lim < list.length ? page[page.length - 1].id : '' }), 500);
        }
        if (p === '/api/photos/show') return json(res, 200, { ok: true });
        const cam = /^\/api\/devices\/([^/]+)\/camera$/.exec(p);
        if (cam) {
          const id = decodeURIComponent(cam[1]);
          if (!st.links[id]?.camera?.on) return json(res, 404, { error: 'no camera stream' });
          res.writeHead(200, { 'Content-Type': 'application/x-orbit-video', 'Cache-Control': 'no-store' });
          res.write(camRec(1, Buffer.from(JSON.stringify(st.camera))));
          const set = camSubs.get(id) || new Set<ServerResponse>();
          camSubs.set(id, set.add(res));
          const ka = setInterval(() => res.write(camRec(0, Buffer.alloc(0))), 2000);
          req.on('close', () => { set.delete(res); clearInterval(ka); });
          return;
        }
        if (p === '/api/phone/screenshots') {
          if (m === 'PUT') {
            for (const k of ['on', 'clipboard', 'save'] as const) if (typeof b[k] === 'boolean') st.shots[k] = b[k];
            if (typeof b.folder === 'string') st.shots.folder = b.folder || st.shots.defaultFolder;
          }
          return json(res, 200, st.shots);
        }
        // PROTOCOL 31: PC screenshots to your devices, the latest received one, another PC's screen saved here
        if (p === '/api/pc/screenshots') {
          const ps = st.pcShots;
          const pick = st.devices.filter((d) => d.id !== st.selfId && ((d.source === 'report' && (d.kind === 'phone' || d.kind === 'tablet')) || (d.agent && d.source === 'agent')));
          if (m === 'PUT') {
            const targets = Array.isArray(b.targets) ? [...new Set(b.targets as unknown[])] : ps.targets;
            if (targets.some((t) => typeof t !== 'string' || !pick.some((d) => d.id === t))) return json(res, 400, { error: 'that device isn’t paired with this PC' });
            if (targets.length > 8) return json(res, 400, { error: 'at most 8 devices' });
            const on = typeof b.on === 'boolean' ? b.on : Array.isArray(b.targets) && !targets.length ? false : ps.on;
            if (on && !targets.length) return json(res, 400, { error: 'pick a device first' });
            Object.assign(ps, { on, targets, status: {}, error: {} });
            if (on) setTimeout(() => {
              if (!ps.on) return;
              for (const t of ps.targets) {
                const d = pick.find((x) => x.id === t);
                // Q is offline and has it off: the status its refusal sets; an offline PC: the send error
                if (t === 'android-9b1c4e7f20a35d68') ps.status[t] = 'Off on Pixel';
                else if (d?.agent && !d.online) ps.error[t] = `Couldn’t reach ${d.name}`;
              }
            }, 1500);
          }
          const devices = pick.map((d) => ({ id: d.id, name: d.name, kind: d.agent ? 'pc' : 'phone', status: ps.status[d.id] || '', error: ps.error[d.id] || '' }));
          return json(res, 200, { on: ps.on, targets: ps.targets, devices, clipboard: ps.clipboard, folders: ps.folders });
        }
        if (p === '/api/phone/screenshots/latest') return json(res, 200, st.latestShot);
        if (p === '/api/phone/screenshots/latest/open') return json(res, 200, { ok: true, name: st.latestShot.name });
        const grab = /^\/api\/devices\/([^/]+)\/screen\/shot$/.exec(p);
        if (grab && m === 'POST') {
          const d = find(decodeURIComponent(grab[1]));
          if (!d || !d.agent) return json(res, 400, { error: 'only PCs share their screen' });
          if (!d.online) return json(res, 502, { error: `Couldn’t reach ${d.name}` });
          const name = `${d.name} ${new Date().toISOString().slice(0, 19).replace('T', ' ').replace(/:/g, '.')}.png`;
          st.latestShot = { name, path: `C:\\Users\\you\\Pictures\\Orbit Screenshots\\${name}`, from: d.name, at: new Date().toISOString() };
          return setTimeout(() => json(res, 200, { ok: true, name, path: st.latestShot.path }), 900);
        }
        if (/\/screen\/info$/.test(p)) return json(res, 200, { enabled: true, monitors: [{ width: 1920, height: 1080, primary: true }] });
        json(res, 404, { error: 'not in the mock' });
      });
      server.httpServer?.once('listening', () => { if (process.env.ORBIT_RING) ring(); });
    },
  };
}
