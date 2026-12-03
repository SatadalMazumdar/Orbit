<!-- SPDX-License-Identifier: GPL-3.0-or-later -->
<script lang="ts">
  // A phone's screen on this PC, over the PC's own adb and the phone's Wireless debugging (PROTOCOL 24). Lazy chunk
  // (sheet "mirror", arg = device id). Not connected yet → a three-step setup card (adb, pair, connect). Then the
  // stream: screenrecord's H.264 in 20.6 records (stream.ts videoParser), decoded with WebCodecs like the PC viewer,
  // on a phone-shaped canvas; the Orbit window takes the phone's shape (app mode) and goes back on close. Mouse →
  // one finger (right-click = Back, middle-click = Home, wheel = scroll), keyboard → text and keys (Esc = Back),
  // Ctrl+Alt shortcuts (mirror.ts). Without the Orbit app on the phone it stays view only, and says why.
  // Files dropped on it go to the phone's Download folder; Apps (Ctrl+Alt+A) lists the phone's apps and starts one.
  import { onMount, tick } from 'svelte';
  import Icon from '../components/Icon.svelte';
  import { api, enc, hooks, post, type ApiError } from '../lib/api';
  import { pref, setPref, mirrorShortcut as pinIdOf, phoneAppShortcut, validPkg } from '../lib/prefs';
  import { notePhoneApp, phoneAppLabel, phoneLaunch, phoneRecents, pushFile } from './phoneapps.svelte';
  import { nameOf } from '../lib/devices';
  import { host } from '../lib/session.svelte';
  import { isPinned, togglePin } from '../lib/shortcuts.svelte';
  import { byId, openUrl } from '../lib/store.svelte';
  import { closeSheet, toast } from '../lib/ui.svelte';
  import { canvasBox, videoParser, type VConfig, type VRec } from './stream';
  import {
    BAR_H, MIRROR_SHORTCUTS, MIRROR_SHORTCUT_KEYS, actEvent, adbStatus, appLetter, appList, buttonAction, mirrorInfo, mirrorKey, mirrorQuery, mirrorQueue,
    mirrorShortcut, parseCode, parsePort, phoneApps, phoneWindow, pushLine, pushPlan, setupStep, splitText, streamMax, touchAt, wheelNotches,
    type AdbStatus, type MAct, type MEv, type PhoneApp,
  } from './mirror';

  // pop: this page is a pop-out window (POST /api/app/popout): no native window modes there
  let { id, pop = false }: { id: string; pop?: boolean } = $props();
  const d = $derived(byId(id));
  const name = $derived(nameOf(d) || 'the phone');
  const PLATFORM_TOOLS = 'https://developer.android.com/tools/releases/platform-tools';

  // ---- setup ----
  const pairedAll = () => { const v = pref<unknown>('mirPaired', null); return v && typeof v === 'object' ? (v as Record<string, boolean>) : {}; };
  let st = $state<AdbStatus | null>(null), loading = $state(true), busy = $state(''), setupErr = $state('');
  let paired = $state(false);
  let pathIn = $state(''), pairPort = $state(''), pairCode = $state(''), connPort = $state('');
  const step = $derived(setupStep(st, paired));
  let mode = $state<'setup' | 'stream'>('setup');

  async function load(auto = true) {
    loading = true; setupErr = '';
    try {
      st = adbStatus(await api(`/api/devices/${enc(id)}/adb`, { timeout: 30000 }));
      if (st.error) setupErr = st.error;
      if (auto && st.connected) start();
    } catch (e) { setupErr = (e as Error).message; } finally { loading = false; }
  }
  function markPaired(on: boolean) {
    paired = on;
    const all = pairedAll();
    if (on) all[id] = true; else delete all[id];
    setPref('mirPaired', { ...all });
  }
  async function saveAdbPath(e: SubmitEvent) {
    e.preventDefault();
    busy = 'path'; setupErr = '';
    try { await api('/api/config', { method: 'PUT', body: { adbPath: pathIn.trim() } }); pathIn = ''; await load(false); }
    catch (x) { setupErr = (x as Error).message; } finally { busy = ''; }
  }
  async function pair(e: SubmitEvent) {
    e.preventDefault();
    const port = parsePort(pairPort), code = parseCode(pairCode);
    if (!port) { setupErr = 'The port is the number after the colon under “Pair device with pairing code”'; return; }
    if (!code) { setupErr = 'The pairing code is the six digits on the phone'; return; }
    busy = 'pair'; setupErr = '';
    try {
      await post(`/api/devices/${enc(id)}/adb/pair`, { port, code }, { timeout: 45000 });
      markPaired(true); pairCode = ''; pairPort = '';
      toast(`Paired with ${name}`);
      if (st) st = { ...st, state: '' };
    } catch (x) { setupErr = (x as Error).message; } finally { busy = ''; }
  }
  async function connect(e: SubmitEvent) {
    e.preventDefault();
    const port = parsePort(connPort);
    if (!port) { setupErr = 'The port is the number after the colon under “IP address & Port” on the Wireless debugging screen'; return; }
    busy = 'connect'; setupErr = '';
    try {
      await post(`/api/devices/${enc(id)}/adb/connect`, { port }, { timeout: 30000 });
      markPaired(true);
      await load(true);
    } catch (x) { setupErr = (x as Error).message; } finally { busy = ''; }
  }
  async function forget() {
    stopStream();
    busy = 'forget';
    try { await api(`/api/devices/${enc(id)}/adb`, { method: 'DELETE' }); markPaired(false); toast(`${name} disconnected · Wireless debugging is still on there`); }
    catch (x) { toast((x as Error).message, { error: true }); } finally { busy = ''; }
    toSetup();
    load(false);
  }

  // ---- stream ----
  let status = $state(''), err = $state(false), live = $state(false), input = $state(false), why = $state(''), warn = $state('');
  let full = $state(false), help = $state(false), stats = $state(false), domFull = false, appShape = '';
  let st2 = $state({ fps: 0, kbps: 0, efps: 0, ekbps: 0, w: 0, h: 0, codec: '' });
  let view = $state<HTMLElement>(), helpBtn = $state<HTMLElement>(), canvas = $state<HTMLCanvasElement>()!, kb = $state<HTMLTextAreaElement>()!;
  let ctl: AbortController | null = null, tickT = 0, rx = 0, nFrames = 0, nBytes = 0, sending = false, down = false;
  let dec: VideoDecoder | null = null, vcfg: VConfig | null = null, needKey = true, decErrs = 0, g: CanvasRenderingContext2D | null = null;
  const q = mirrorQueue(), wheel = wheelNotches();
  const dpr = () => devicePixelRatio || 1;
  const say = (m: string, isErr = false) => { status = m; err = isErr; };
  const focusScreen = () => kb?.focus({ preventScroll: true });

  function closeDecoder() {
    try { if (dec && dec.state !== 'closed') dec.close(); } catch { /* closed */ }
    dec = null; needKey = true;
  }
  function stopStream() {
    ctl?.abort(); ctl = null; live = false; down = false;
    clearInterval(tickT); q.clear(); closeDecoder(); vcfg = null; g = null;
  }
  function toSetup() {
    stopStream();
    mode = 'setup'; appShape = '';
    winMode('normal');
  }

  async function start() {
    stopStream();
    mode = 'stream'; warn = ''; why = ''; input = false;
    if (typeof VideoDecoder === 'undefined') { say('This window can’t decode H.264 video (WebCodecs is missing).', true); return; }
    const c = new AbortController();
    ctl = c;
    say('Connecting…');
    await tick();
    try {
      const res = await fetch(`/api/devices/${enc(id)}/mirror/stream?${mirrorQuery(6000, streamMax(Math.max(screen.width, screen.height), dpr()))}`,
        { cache: 'no-store', credentials: 'same-origin', signal: c.signal });
      if (!res.ok) {
        const j = await res.json().catch(() => null);
        if (ctl !== c) return;
        if (res.status === 401 && j?.error === 'unauthorized') hooks.lost();
        if (res.status === 409) { ctl = null; setupErr = j?.error || 'Not connected'; toSetup(); load(false); return; }
        throw new Error(j?.error || `Request failed (${res.status})`);
      }
      const reader = res.body!.getReader(), feed = videoParser((r) => onRec(r, c));
      rx = Date.now();
      clearInterval(tickT);
      tickT = window.setInterval(() => {
        if (ctl !== c) return;
        if (Date.now() - rx > 8000) { stopStream(); say('The phone stopped sending its screen.', true); return; } // keep-alives every 2 s
        st2.fps = nFrames; st2.kbps = Math.round((nBytes * 8) / 1000); nFrames = 0; nBytes = 0;
      }, 1000);
      for (;;) {
        const { done, value } = await reader.read();
        if (done) break;
        rx = Date.now(); nBytes += value.length;
        feed(value);
      }
      if (!c.signal.aborted && ctl === c) { ctl = null; live = false; if (!err) say('The phone’s screen closed.', true); }
    } catch (e) {
      if (!c.signal.aborted && ctl === c) { ctl = null; live = false; say((e as Error).name === 'TypeError' ? "Can't reach Orbit" : (e as Error).message, true); }
    } finally { if (ctl === c || !ctl) clearInterval(tickT); }
  }

  function onRec(r: VRec, c: AbortController) {
    if (ctl !== c) return;
    if (r.type === 1) onConfig(r.config);
    else if (r.type === 2) onFrame(r.key, r.ms, r.data);
    else if (r.type === 4) onInfo(r.info);
  }
  function configure() {
    if (!vcfg) return;
    try {
      if (!dec || dec.state === 'closed') {
        const dd: VideoDecoder = new VideoDecoder({ output: (f) => onOutput(f, dd), error: () => onDecErr(dd) });
        dec = dd;
      }
      dec.configure({ codec: vcfg.codec, codedWidth: vcfg.w, codedHeight: vcfg.h, optimizeForLatency: true, hardwareAcceleration: decErrs ? 'no-preference' : 'prefer-hardware' });
      needKey = true;
    } catch { closeDecoder(); onDecErr(null); }
  }
  function onConfig(cf: VConfig) {
    vcfg = cf;
    Object.assign(st2, { w: cf.w, h: cf.h, codec: cf.codec });
    configure();
    shape();
  }
  function onFrame(key: boolean, ms: number, data: Uint8Array) {
    if (!vcfg) return;
    if (!dec || dec.state !== 'configured') { if (!key) return; configure(); if (!dec) return; }
    if (!key && needKey) return; // the next config brings a key frame (the agent restarts the recorder after an error)
    try { dec.decode(new EncodedVideoChunk({ type: key ? 'key' : 'delta', timestamp: ms * 1000, data })); needKey = false; }
    catch { closeDecoder(); }
  }
  function onOutput(f: VideoFrame, dd: VideoDecoder) {
    try {
      if (dd !== dec || !canvas || !ctl) return;
      const w = f.displayWidth, h = f.displayHeight;
      if (canvas.width !== w || canvas.height !== h) { canvas.width = w; canvas.height = h; g = null; sizeCanvas(); }
      (g ??= canvas.getContext('2d', { alpha: false, desynchronized: true }))?.drawImage(f, 0, 0, w, h);
    } finally { f.close(); }
    nFrames++; decErrs = 0;
    if (!live) { live = true; say(''); focusScreen(); }
  }
  function onDecErr(dd: VideoDecoder | null) {
    if (dd && dd !== dec) return;
    dec = null; needKey = true;
    if (++decErrs > 5) { stopStream(); say('This window couldn’t decode the phone’s video.', true); return; }
    start(); // a fresh recorder: a new config and key frame
  }
  function onInfo(raw: unknown) {
    const i = mirrorInfo(raw);
    if (i.fps != null) st2.efps = i.fps;
    if (i.kbps != null) st2.ekbps = i.kbps;
    if (i.input != null) { input = i.input; if (i.input) why = ''; }
    if (i.why) why = i.why;
    if (i.error) {
      if (i.fatal) { stopStream(); say(i.error, true); }
      else { warn = i.error; setTimeout(() => { if (warn === i.error) warn = ''; }, 6000); }
    }
  }

  // ---- sizing: the phone fits the view; the Orbit window takes the phone's shape ----
  let cw = $state(0), ch = $state(0);
  function sizeCanvas() {
    if (!view || !canvas || canvas.width < 16) return;
    const b = canvasBox(canvas.width, canvas.height, view.clientWidth - 16, view.clientHeight - 16, dpr(), true);
    if (b) { cw = b.w; ch = b.h; }
  }
  function shape() {
    if (!vcfg || full) return;
    const k = vcfg.w > vcfg.h ? 'land' : 'port';
    if (k === appShape) return;
    appShape = k;
    winMode('app', phoneWindow(vcfg.w, vcfg.h, screen.availWidth, screen.availHeight));
  }
  async function winMode(m: 'normal' | 'app' | 'full', box?: { w: number; h: number }) {
    if (pop) { // a pop-out window has no native modes: the DOM goes full screen in it
      if (m === 'full') { if (!document.fullscreenElement) { domFull = true; await document.documentElement.requestFullscreen?.().catch(() => { domFull = false; }); } }
      else if (document.fullscreenElement) { domFull = false; document.exitFullscreen().catch(() => {}); }
      return;
    }
    if (m === 'full' && host.mac && !document.fullscreenElement) { domFull = true; document.documentElement.requestFullscreen?.().catch(() => { domFull = false; }); }
    const r = await post<{ native?: boolean }>('/api/app/window', m === 'app' ? { mode: 'app', title: `${name} — Orbit`, ...(box || {}) } : { mode: m }).catch(() => null);
    if (m === 'full') { if ((!r || r.native === false) && !document.fullscreenElement && !domFull) { domFull = true; await document.documentElement.requestFullscreen?.().catch(() => { domFull = false; }); } }
    else if (document.fullscreenElement) { domFull = false; document.exitFullscreen().catch(() => {}); }
  }
  // Back to Orbit while mirroring: the phone moves to a window of its own (Windows), Orbit's window shows Orbit again;
  // in that window the same button brings Orbit's window up. A Mac has no such window yet: the phone's screen closes.
  const canPop = $derived(!host.mac);
  async function toOrbit() {
    if (pop) return void post('/api/app/popout', { show: 'orbit' }).catch(() => {});
    if (!canPop) { closeSheet(); return toast(`Closed ${name}’s screen · on ${host.here} it can’t stay open in a window of its own yet`); }
    try {
      const r = await post<{ native?: boolean }>('/api/app/popout', { kind: 'mirror', device: id });
      if (r.native === false) return toast(`A separate window isn’t available on ${host.here}`, { error: true });
      closeSheet(); // the new window connects again
    } catch (e) { toast((e as Error).message, { error: true }); }
  }
  function toggleFull() {
    full = !full;
    if (full) winMode('full');
    else { appShape = ''; if (vcfg) shape(); else winMode('normal'); }
    focusScreen();
  }

  // ---- input: in order, one request at a time ----
  function send(...evs: MEv[]) {
    if (!ctl) return;
    for (const e of evs) q.push(e);
    flush();
  }
  async function flush() {
    if (sending || !q.size || !ctl) return;
    const events = q.take(200);
    sending = true;
    try { await post(`/api/devices/${enc(id)}/mirror/input`, { events }, { timeout: 8000 }); }
    catch (e) { q.clear(); const x = e as ApiError; if (x.status === 409) why = x.message; else toast(x.message, { error: true }); }
    finally { sending = false; flush(); }
  }
  function noInput() {
    if (input) return false;
    toast(why ? `View only: ${why}` : 'Touch and keys start once the phone’s input helper is ready', { error: !!why });
    return true;
  }
  function pointer(ev: PointerEvent) {
    const at = touchAt(ev.clientX, ev.clientY, canvas.getBoundingClientRect());
    if (ev.type === 'pointermove') { if (down) send({ t: 'move', ...at }); return; }
    ev.preventDefault();
    focusScreen();
    const a = buttonAction(ev.button);
    if (ev.type === 'pointerdown') {
      if (noInput()) return;
      if (a === 'touch') { down = true; canvas.setPointerCapture?.(ev.pointerId); send({ t: 'down', ...at }); }
      else if (a === 'back' || a === 'home') send({ t: 'key', k: a });
    } else if (down && a === 'touch') { down = false; send({ t: 'up', ...at }); }
  }
  function cancelTouch(ev: PointerEvent) {
    if (!down) return;
    down = false;
    send({ t: 'up', ...touchAt(ev.clientX, ev.clientY, canvas.getBoundingClientRect()) });
  }
  function onWheel(ev: WheelEvent) {
    ev.preventDefault();
    const n = wheel(ev.deltaY, ev.deltaX, ev.deltaMode);
    if (n && input) send({ t: 'scroll', ...touchAt(ev.clientX, ev.clientY, canvas.getBoundingClientRect()), ...n });
  }
  function act(a: MAct | null) {
    if (!a) return;
    if (a === 'full') return toggleFull();
    if (a === 'bye') return void closeSheet();
    if (a === 'orbit') return void toOrbit();
    if (a === 'help') { help = !help; if (help) tick().then(() => helpBtn?.focus()); else focusScreen(); return; }
    if (a === 'apps') return toggleApps();
    const e = actEvent(a);
    if (e && !noInput()) send(e);
    focusScreen();
  }
  function onKey(ev: KeyboardEvent) {
    ev.stopPropagation(); // Esc, Tab and arrows belong to the phone while its screen has focus
    const sc = mirrorShortcut(ev);
    if (sc) { ev.preventDefault(); return act(sc); }
    const pasteKey = host.mac ? ev.metaKey && !ev.ctrlKey : ev.ctrlKey && !ev.metaKey;
    if ((pasteKey && !ev.altKey && ev.code === 'KeyV') || (ev.shiftKey && ev.key === 'Insert')) return; // the paste event follows
    const e = mirrorKey(ev);
    if (!e || e.t === 'text') return; // text arrives through the textarea (IME, dictation)
    ev.preventDefault();
    if (!noInput()) send(e);
  }
  function onText() {
    const s = kb.value;
    kb.value = '';
    if (s && !noInput()) send({ t: 'text', s });
  }
  function onPaste(ev: ClipboardEvent) {
    ev.preventDefault(); ev.stopPropagation();
    const s = ev.clipboardData?.getData('text/plain') || '';
    if (!s || noInput()) return;
    if (s.length > 64000) return toast('That’s too much text to type on the phone', { error: true });
    send(...splitText(s).map((x): MEv => ({ t: 'text', s: x })));
  }
  function onWinKey(ev: KeyboardEvent) {
    if (ev.defaultPrevented) return;
    const sc = mirrorShortcut(ev);
    if (sc) { ev.preventDefault(); return act(sc); }
    if (ev.key === 'Escape' && help) { ev.preventDefault(); help = false; focusScreen(); }
    else if (ev.key === 'Escape' && appsOpen) { ev.preventDefault(); closeApps(); }
    else if (ev.key === 'Escape' && mode === 'setup') { ev.preventDefault(); closeSheet(); }
  }

  // ---- the phone's apps: a searchable grid, recently launched first; a tile starts the app on the phone ----
  let appsOpen = $state(false), apps = $state<PhoneApp[] | null>(null), appsErr = $state(''), appsBusy = $state(false), appsQ = $state('');
  let recent = $state<string[]>([]), noIcon = $state<Record<string, boolean>>({}), appsIn = $state<HTMLInputElement>();
  const shown = $derived(apps ? appList(apps, recent, appsQ) : []);
  const iconUrl = (pkg: string) => `/api/devices/${enc(id)}/mirror/icon?pkg=${enc(pkg)}`;
  async function loadApps() {
    appsBusy = true; appsErr = '';
    try { apps = phoneApps(await api(`/api/devices/${enc(id)}/mirror/apps`, { timeout: 40000 })); }
    catch (e) { appsErr = (e as Error).message; } finally { appsBusy = false; }
  }
  function toggleApps() {
    if (appsOpen) return closeApps();
    if (noInput()) return;
    help = false; appsOpen = true; appsQ = ''; recent = phoneRecents(id);
    if (!apps && !appsBusy) loadApps();
    tick().then(() => appsIn?.focus());
  }
  function closeApps() { appsOpen = false; focusScreen(); }
  async function launch(app: PhoneApp) {
    if (noInput()) return;
    appsOpen = false;
    focusScreen();
    try {
      await post(`/api/devices/${enc(id)}/mirror/launch`, { pkg: app.pkg }, { timeout: 35000 });
      notePhoneApp(id, app); recent = phoneRecents(id);
    } catch (e) { toast((e as Error).message, { error: true }); }
  }
  const appPin = (pkg: string) => phoneAppShortcut(id, pkg);
  function pinApp(app: PhoneApp) {
    notePhoneApp(id, app); // keeps its name for Home's tile
    togglePin(appPin(app.pkg), `${app.label} on ${name}`);
  }
  // A Home shortcut (phoneapp:…) asked for an app: started once the phone takes input.
  $effect(() => {
    if (!input || !live || phoneLaunch.dev !== id || !validPkg(phoneLaunch.pkg)) return;
    const pkg = phoneLaunch.pkg, fresh = Date.now() - phoneLaunch.at < 120000;
    phoneLaunch.pkg = '';
    if (fresh) launch({ pkg, label: apps?.find((a) => a.pkg === pkg)?.label || phoneAppLabel(id, pkg) || pkg });
  });

  // ---- files dropped on the phone: one at a time into its Download folder ----
  let dragOver = $state(false), pushing = $state(''), pushPct = $state(0), pushCtl: AbortController | null = null;
  const hasFiles = (ev: DragEvent) => !!ev.dataTransfer && [...ev.dataTransfer.types].includes('Files');
  function onDragOver(ev: DragEvent) {
    if (!hasFiles(ev)) return;
    ev.preventDefault();
    ev.dataTransfer!.dropEffect = input && !pushing ? 'copy' : 'none';
    dragOver = true;
  }
  function onDragLeave(ev: DragEvent) { if (ev.target === ev.currentTarget || !view?.contains(ev.relatedTarget as Node)) dragOver = false; }
  async function onDrop(ev: DragEvent) {
    if (!hasFiles(ev)) return;
    ev.preventDefault();
    dragOver = false;
    if (pushing) return toast('Wait for the files on their way to finish', { error: true });
    if (noInput()) return;
    const items = [...(ev.dataTransfer?.items || [])].filter((i) => i.kind === 'file');
    const files = items.flatMap((i) => {
      const f = i.getAsFile();
      return f ? [Object.assign(f, { dir: !!i.webkitGetAsEntry?.()?.isDirectory })] : [];
    });
    const { go, skip } = pushPlan(files);
    for (const s of skip) toast(`${s.file.name} wasn’t sent: ${s.why}`, { error: true });
    if (go.length) await pushAll(go);
  }
  async function pushAll(files: File[]) {
    const c = new AbortController();
    pushCtl = c;
    let done = 0;
    try {
      for (const [i, f] of files.entries()) {
        if (c.signal.aborted) break;
        pushing = pushLine(f.name, 0, f.size, i + 1, files.length); pushPct = 0;
        try {
          await pushFile(id, f, (sent, total) => { pushing = pushLine(f.name, sent, total, i + 1, files.length); pushPct = total ? Math.min(100, Math.floor((sent / total) * 100)) : 0; }, c.signal);
          done++;
        } catch (e) { if (!c.signal.aborted) toast(`${f.name}: ${(e as Error).message}`, { error: true }); }
      }
    } finally { pushing = ''; pushCtl = null; }
    if (done) toast(done === 1 ? `Saved to Downloads on ${name}` : `${done} files saved to Downloads on ${name}`);
  }
  function cancelPush() { pushCtl?.abort(); }

  const pinId = $derived(pinIdOf(id));
  const capMods = $derived(host.mac ? ['⌃', '⌥'] : ['Ctrl', 'Alt']);
  const cap = (k: string) => (k === 'enter' ? 'Enter' : k === 'slash' ? '/' : k.toUpperCase());
  const tip = (label: string, k: string) => `${label} · ${capMods.join('+')}+${cap(k)}`;

  onMount(() => {
    paired = pairedAll()[id] === true;
    load(true);
    const fs = () => { if (!document.fullscreenElement && full && domFull) { domFull = false; toggleFull(); } sizeCanvas(); };
    const vis = () => { if (document.visibilityState !== 'visible' && ctl) { stopStream(); say('Paused while the window was hidden.'); } };
    document.addEventListener('fullscreenchange', fs);
    document.addEventListener('visibilitychange', vis);
    return () => {
      stopStream();
      pushCtl?.abort();
      document.removeEventListener('fullscreenchange', fs);
      document.removeEventListener('visibilitychange', vis);
      if (document.fullscreenElement) document.exitFullscreen().catch(() => {});
      if (!pop) post('/api/app/window', { mode: 'normal' }).catch(() => {}); // a pop-out window closes instead (App)
    };
  });
  $effect(() => {
    const v = view;
    if (!v) return;
    const ro = new ResizeObserver(() => sizeCanvas());
    ro.observe(v);
    return () => ro.disconnect();
  });
</script>

<svelte:window onkeydown={onWinKey} />

<div class="mir" role="dialog" aria-modal="true" aria-label={`${name}’s screen`} tabindex="-1"
  ondragover={(e) => { if (hasFiles(e)) e.preventDefault(); }} ondrop={(e) => { if (hasFiles(e)) { e.preventDefault(); dragOver = false; } }}>
  {#if mode === 'setup'}
    <div class="setup">
      <header>
        <Icon name="phone" size={20} /><h2>{name}’s screen on {host.here}</h2>
        <button type="button" class="ib sm" onclick={() => closeSheet()} aria-label="Close"><Icon name="close" size={16} /></button>
      </header>
      <p class="lead">Orbit shows and controls an Android phone through Google’s <b>adb</b> and the phone’s <b>Wireless debugging</b> (Android 11 or newer). Nothing is installed on this PC by Orbit.</p>
      {#if loading && !st}
        <p class="muted"><span class="spin"></span> Checking…</p>
      {:else}
        <ol class="steps">
          <li class:done={!!st?.adb} class:cur={step === 'adb'}>
            <span class="n">{#if st?.adb}<Icon name="check" size={14} />{:else}1{/if}</span>
            <div>
              <b>adb on this PC</b>
              {#if st?.adb}
                <p class="muted mono small" title={st.adb}>Found · {st.version || 'adb'} · {st.adb}</p>
              {:else}
                <p>Install Android platform-tools (free, from Google), then check again — or tell Orbit where <span class="mono">adb</span> is.</p>
                <div class="row">
                  <button type="button" class="btn sm primary press" onclick={() => openUrl(PLATFORM_TOOLS)}><Icon name="link" size={14} />Get platform-tools</button>
                  <button type="button" class="btn sm press" disabled={loading} onclick={() => load(true)}><Icon name="refresh" size={14} />Check again</button>
                </div>
                <form onsubmit={saveAdbPath}>
                  <input class="input mono" bind:value={pathIn} placeholder={host.mac ? '/Users/you/Library/Android/sdk/platform-tools' : 'C:\\platform-tools\\adb.exe'} aria-label="Path to adb" autocomplete="off" spellcheck="false" />
                  <button class="btn sm press" disabled={!pathIn.trim() || busy === 'path'}>Use this adb</button>
                </form>
              {/if}
            </div>
          </li>
          <li class:done={!!st?.adb && step !== 'pair' && step !== 'adb'} class:cur={step === 'pair'}>
            <span class="n">{#if st?.adb && step !== 'pair' && step !== 'adb'}<Icon name="check" size={14} />{:else}2{/if}</span>
            <div>
              <b>Pair (once)</b>
              {#if step === 'pair'}
                <p>On the phone: <i>Settings → Developer options → Wireless debugging</i> → turn it on → <i>Pair device with pairing code</i>. Type the port (after the colon) and the six-digit code it shows.</p>
                <form onsubmit={pair}>
                  <input class="input mono port" bind:value={pairPort} inputmode="numeric" placeholder="Port, e.g. 37099" aria-label="Pairing port" autocomplete="off" />
                  <input class="input mono code" bind:value={pairCode} inputmode="numeric" placeholder="123456" maxlength="7" aria-label="Pairing code" autocomplete="one-time-code" />
                  <button class="btn sm primary press" disabled={busy === 'pair'}>{#if busy === 'pair'}<span class="spin"></span>{/if}Pair</button>
                </form>
                <button type="button" class="link" onclick={() => markPaired(true)}>Already paired with this PC? Skip</button>
              {:else if paired || st?.serial}
                <p class="muted small">Paired.</p>
              {/if}
            </div>
          </li>
          <li class:done={step === 'ready'} class:cur={step === 'connect'}>
            <span class="n">{#if step === 'ready'}<Icon name="check" size={14} />{:else}3{/if}</span>
            <div>
              <b>Connect</b>
              {#if step === 'connect'}
                <p>On the <i>Wireless debugging</i> screen, type the port under <i>IP address &amp; Port</i> (it changes each time debugging is turned on).</p>
                <form onsubmit={connect}>
                  <input class="input mono port" bind:value={connPort} inputmode="numeric" placeholder="Port, e.g. 41237" aria-label="Wireless debugging port" autocomplete="off" />
                  <button class="btn sm primary press" disabled={busy === 'connect'}>{#if busy === 'connect'}<span class="spin"></span>{/if}Connect</button>
                </form>
                {#if paired && !st?.serial}<button type="button" class="link" onclick={() => markPaired(false)}>Not paired yet? Pair first</button>{/if}
              {:else if step === 'ready'}
                <p class="muted small">Connected · {st?.serial}</p>
                <div class="row"><button type="button" class="btn sm primary press" onclick={start}><Icon name="phone" size={14} />Show the screen</button></div>
              {/if}
            </div>
          </li>
        </ol>
        {#if st?.adb}
          <p class="ip muted small">
            {#if st.host}Phone address used: <span class="mono">{st.host}</span> (its Tailscale address when it has one){:else}<span class="bad">Orbit doesn’t know {name}’s address yet — open Orbit on the phone so it checks in.</span>{/if}
          </p>
        {/if}
        {#if setupErr}<p class="bad small" role="alert">{setupErr}</p>{/if}
        {#if st?.serial}<button type="button" class="link danger" disabled={busy === 'forget'} onclick={forget}>Disconnect and forget {name}</button>{/if}
      {/if}
    </div>
  {:else}
    <div class="bar" class:gone={full} role="toolbar" aria-label="Phone controls" style:height={`${BAR_H}px`}>
      <span class="nm" title={name}>{name}</span>
      <button type="button" class="ib sm" onclick={() => act('back')} title={tip('Back', 'b')} aria-label="Back"><Icon name="chevron_left" size={16} /></button>
      <button type="button" class="ib sm" onclick={() => act('home')} title={tip('Home', 'h')} aria-label="Home"><Icon name="home" size={15} /></button>
      <button type="button" class="ib sm" onclick={() => act('recents')} title={tip('Recent apps', 'r')} aria-label="Recent apps"><Icon name="app_window" size={15} /></button>
      <button type="button" class="ib sm" onclick={() => act('rotate')} title={tip('Rotate', 't')} aria-label="Rotate"><Icon name="restart" size={15} /></button>
      <button type="button" class="ib sm" onclick={() => act('volume_down')} title={tip('Volume down', 'd')} aria-label="Volume down"><Icon name="volume_down" size={15} /></button>
      <button type="button" class="ib sm" onclick={() => act('volume_up')} title={tip('Volume up', 'u')} aria-label="Volume up"><Icon name="volume_up" size={15} /></button>
      <button type="button" class="ib sm" onclick={() => act('power')} title={tip('Power', 'p')} aria-label="Power"><Icon name="power" size={15} /></button>
      <button type="button" class="ib sm" class:on={appsOpen} onclick={() => act('apps')} title={tip('Apps', 'a')} aria-label="The phone’s apps"><Icon name="grip" size={15} /></button>
      <span class="sep"></span>
      <button type="button" class="ib sm" class:on={isPinned(pinId)} onclick={() => togglePin(pinId, `Phone screen · ${name}`)} aria-label={isPinned(pinId) ? 'Remove from Home' : 'Pin to Home'} title={isPinned(pinId) ? 'On Home' : 'Pin to Home'}><Icon name={isPinned(pinId) ? 'pin' : 'pin_off'} size={14} /></button>
      <button type="button" class="ib sm" bind:this={helpBtn} class:on={help} onclick={() => act('help')} title={tip('Keyboard shortcuts', 'slash')} aria-label="Keyboard shortcuts"><Icon name="help" size={15} /></button>
      <button type="button" class="ib sm" onclick={toOrbit} title={tip(pop ? 'Show Orbit' : canPop ? 'Open in a new window, back to Orbit' : 'Close the phone’s screen, back to Orbit', 'o')}
        aria-label={pop ? 'Show Orbit' : canPop ? 'Back to Orbit: open the phone’s screen in a new window' : 'Back to Orbit: close the phone’s screen'}><Icon name="orbit" size={15} /></button>
      <button type="button" class="ib sm" onclick={toggleFull} title={tip(full ? 'Exit full screen' : 'Full screen', 'enter')} aria-label={full ? 'Exit full screen' : 'Full screen'}><Icon name={full ? 'shrink' : 'expand'} size={15} /></button>
      <button type="button" class="ib sm bye" onclick={() => closeSheet()} title={tip('Close', 'x')} aria-label="Close"><Icon name="close" size={15} /></button>
    </div>
    <div class="view" bind:this={view} style:top={full ? '0' : `${BAR_H}px`} role="presentation" ondragover={onDragOver} ondragenter={onDragOver}
      ondragleave={onDragLeave} ondrop={onDrop}>
      <div class="phone" class:live style:width={cw ? `${cw}px` : null} style:height={ch ? `${ch}px` : null}>
        <canvas bind:this={canvas} width="9" height="20" onpointerdown={pointer} onpointermove={pointer} onpointerup={pointer} onpointercancel={cancelTouch}
          onlostpointercapture={cancelTouch} oncontextmenu={(e) => e.preventDefault()} onauxclick={(e) => e.preventDefault()} onwheel={onWheel}
          ondblclick={() => stats = !stats} aria-label={`${name}’s screen: click to touch, type to write`}></canvas>
      </div>
      <textarea class="kb" bind:this={kb} onkeydown={onKey} onpaste={onPaste} oninput={(e) => { if (!(e as unknown as InputEvent).isComposing) onText(); }}
        oncompositionend={onText} aria-label={`Keyboard for ${name}`} autocomplete="off" autocapitalize="off" spellcheck="false"></textarea>
      {#if status}
        <div class="st" class:err role="status">
          {#if !err}<span class="spin"></span>{/if}<span>{status}</span>
          {#if err}<button type="button" class="btn sm press" onclick={start}>Reconnect</button><button type="button" class="btn sm press" onclick={() => { toSetup(); load(false); }}>Setup</button>{/if}
        </div>
      {/if}
      {#if live && (warn || (!input && why))}
        <div class="note" role="status">{warn || `View only · ${why}`}</div>
      {/if}
      {#if dragOver}
        <div class="drop" aria-hidden="true"><Icon name="upload" size={28} /><span>{input ? `Drop to save in ${name}’s Downloads` : `View only · ${why || 'input isn’t ready'}`}</span></div>
      {/if}
      {#if pushing}
        <div class="push" role="status">
          <span class="pl">{pushing}</span>
          <span class="bar2"><span style:width={`${pushPct}%`}></span></span>
          <button type="button" class="ib sm" onclick={cancelPush} aria-label="Stop sending" title="Stop sending"><Icon name="close" size={13} /></button>
        </div>
      {/if}
      {#if stats}
        <div class="stats mono" aria-hidden="true">
          <span>{st2.w}×{st2.h} · {st2.codec}</span>
          <span>{st2.fps} fps shown · {st2.kbps} kbps · sent {st2.efps} fps</span>
          <span>input {input ? 'on' : 'off'}</span>
        </div>
      {/if}
    </div>
    {#if help}
      <div class="ovl" role="presentation" onpointerdown={(e) => { if (e.target === e.currentTarget) { help = false; focusScreen(); } }}>
        <div class="pbox" role="dialog" aria-modal="true" aria-label="Keyboard shortcuts">
          <h2>Keyboard shortcuts</h2>
          <table>
            <tbody>
              {#each MIRROR_SHORTCUT_KEYS as k (k)}
                <tr><td>{#each capMods as m (m)}<kbd>{m}</kbd>{/each}<kbd>{cap(k)}</kbd></td><td>{MIRROR_SHORTCUTS[k][1]}</td></tr>
              {/each}
            </tbody>
          </table>
          <p class="small muted">Click = tap, drag = swipe, right-click = Back, middle-click = Home, wheel = scroll. Typing goes to the phone; Esc = Back, Backspace deletes, Ctrl+V types this PC’s clipboard. Drop files on the phone to save them in its Downloads. Double-click the picture for stats.</p>
          <button type="button" class="btn sm press" onclick={() => { help = false; focusScreen(); }}>Close</button>
        </div>
      </div>
    {/if}
    {#if appsOpen}
      <div class="ovl" role="presentation" onpointerdown={(e) => { if (e.target === e.currentTarget) closeApps(); }}>
        <div class="pbox apps" role="dialog" aria-modal="true" aria-label={`${name}’s apps`}>
          <div class="ahead">
            <input class="input" bind:this={appsIn} bind:value={appsQ} placeholder={`Search ${name}’s apps`} aria-label="Search apps" autocomplete="off" spellcheck="false"
              onkeydown={(e) => { if (e.key === 'Enter' && shown[0]) { e.preventDefault(); launch(shown[0]); } }} />
            <button type="button" class="ib sm" disabled={appsBusy} onclick={loadApps} title="Load the list again" aria-label="Load the list again"><Icon name="refresh" size={14} /></button>
            <button type="button" class="ib sm" onclick={closeApps} aria-label="Close"><Icon name="close" size={15} /></button>
          </div>
          {#if appsBusy && !apps}
            <p class="muted small"><span class="spin"></span> Asking {name} for its apps…</p>
          {:else if appsErr}
            <p class="bad small" role="alert">{appsErr}</p>
          {:else if apps && !shown.length}
            <p class="muted small">{appsQ ? 'No app matches.' : 'No apps to open.'}</p>
          {/if}
          <div class="agrid" role="list">
            {#each shown as a (a.pkg)}
              <div class="atile" role="listitem">
                <button type="button" class="aopen" onclick={() => launch(a)} title={`${a.label} · ${a.pkg}`}>
                  {#if noIcon[a.pkg]}<span class="letter" aria-hidden="true">{appLetter(a.label)}</span>
                  {:else}<img src={iconUrl(a.pkg)} alt="" width="40" height="40" loading="lazy" onerror={() => { noIcon[a.pkg] = true; }} />{/if}
                  <span class="al">{a.label}</span>
                  {#if recent.includes(a.pkg) && !appsQ}<span class="rec" aria-label="Recently opened"></span>{/if}
                </button>
                {#if validPkg(a.pkg)}
                  <button type="button" class="apin ib sm" class:on={isPinned(appPin(a.pkg))} onclick={() => pinApp(a)}
                    aria-label={isPinned(appPin(a.pkg)) ? `Remove ${a.label} from Home` : `Pin ${a.label} to Home`} title={isPinned(appPin(a.pkg)) ? 'On Home' : 'Pin to Home'}>
                    <Icon name={isPinned(appPin(a.pkg)) ? 'pin' : 'pin_off'} size={12} /></button>
                {/if}
              </div>
            {/each}
          </div>
        </div>
      </div>
    {/if}
  {/if}
</div>

<style>
  .mir { position: fixed; inset: 0; z-index: 45; background: #0b0b0d; color: var(--text); }
  .setup {
    position: absolute; top: 50%; left: 50%; translate: -50% -50%; width: min(560px, calc(100vw - 24px)); max-height: calc(100vh - 24px); overflow: auto;
    display: flex; flex-direction: column; gap: 12px; padding: 18px; border-radius: 18px; background: var(--raised); border: 1px solid var(--line);
  }
  .setup header { display: flex; align-items: center; gap: 10px; }
  .setup h2 { flex: 1; font-size: 16px; font-weight: 600; }
  .lead { font-size: 13px; color: var(--muted); }
  .steps { list-style: none; display: flex; flex-direction: column; gap: 12px; padding: 0; margin: 0; }
  .steps li { display: flex; gap: 12px; opacity: .6; }
  .steps li.cur, .steps li.done { opacity: 1; }
  .steps li > div { display: flex; flex-direction: column; gap: 6px; min-width: 0; flex: 1; font-size: 13px; }
  .n { flex: none; display: grid; place-items: center; width: 24px; height: 24px; border-radius: 50%; background: var(--bg); font-size: 12px; font-weight: 600; }
  li.cur .n { background: var(--accent); color: var(--accent-text); }
  li.done .n { background: color-mix(in srgb, var(--live) 22%, var(--bg)); color: var(--live); }
  form, .row { display: flex; gap: 8px; flex-wrap: wrap; align-items: center; }
  form .input { flex: 1; min-width: 120px; }
  .input.port { max-width: 170px; }
  .input.code { max-width: 110px; letter-spacing: .12em; }
  .small { font-size: 12px; }
  .mono.small { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .bad { color: var(--bad); }
  .link { align-self: flex-start; padding: 0; font-size: 12px; color: var(--muted); text-decoration: underline; background: none; }
  .link.danger { color: var(--danger); }
  .bar {
    position: absolute; top: 0; left: 0; right: 0; display: flex; align-items: center; justify-content: center; gap: 1px; padding: 0 6px; z-index: 2;
    background: var(--glass); backdrop-filter: blur(16px); border-bottom: 1px solid var(--line); transition: translate var(--dur-smooth) var(--ease-smooth);
  }
  .bar.gone { translate: 0 -100%; }
  .bar.gone:hover, .bar.gone:focus-within { translate: 0 0; }
  .nm { flex: 1; min-width: 0; padding: 0 6px; font-size: 12px; font-weight: 500; overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
  .sep { width: 1px; height: 18px; margin: 0 4px; background: var(--line); }
  .bye:hover { color: var(--danger) !important; }
  .view { position: absolute; left: 0; right: 0; bottom: 0; display: grid; place-items: center; overflow: hidden; }
  .phone { position: relative; border-radius: 18px; overflow: hidden; background: #000; box-shadow: 0 0 0 1px #ffffff1a, 0 18px 50px -20px #000; min-width: 60px; min-height: 120px; }
  canvas { display: block; width: 100%; height: 100%; touch-action: none; cursor: default; }
  .kb { position: absolute; left: -9999px; width: 1px; height: 1px; opacity: 0; }
  .st { position: absolute; display: flex; align-items: center; gap: 10px; padding: 10px 14px; border-radius: 14px; background: var(--raised); font-size: 13px; max-width: calc(100% - 24px); }
  .st.err { color: var(--bad); }
  .note { position: absolute; bottom: 10px; left: 50%; translate: -50% 0; padding: 6px 12px; border-radius: 10px; background: #000c; color: #eee; font-size: 12px; max-width: calc(100% - 24px); text-align: center; }
  .stats { position: absolute; top: 8px; left: 8px; display: flex; flex-direction: column; padding: 6px 9px; border-radius: 9px; background: #000b; color: #e6e6e6; font-size: 11px; pointer-events: none; }
  .ovl { position: absolute; inset: 0; z-index: 3; display: grid; place-items: center; background: #0007; }
  .pbox { display: flex; flex-direction: column; gap: 8px; width: min(420px, calc(100vw - 24px)); padding: 14px; border-radius: 16px; background: var(--raised); border: 1px solid var(--line); }
  .pbox h2 { font-size: 15px; font-weight: 600; }
  .pbox .btn { align-self: flex-end; }
  table { border-collapse: collapse; font-size: 13px; }
  td { padding: 3px 4px; }
  td:first-child { white-space: nowrap; display: flex; gap: 3px; }
  .drop { position: absolute; inset: 8px; display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 10px; border-radius: 18px;
    border: 2px dashed color-mix(in srgb, var(--accent) 70%, transparent); background: #000a; color: #eee; font-size: 14px; pointer-events: none; z-index: 2; }
  .push { position: absolute; top: 10px; left: 50%; translate: -50% 0; display: flex; align-items: center; gap: 10px; padding: 6px 6px 6px 12px; border-radius: 12px;
    background: var(--raised); border: 1px solid var(--line); font-size: 12px; width: min(420px, calc(100% - 24px)); z-index: 2; }
  .pl { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .bar2 { flex: none; width: 80px; height: 4px; border-radius: 2px; background: var(--line); overflow: hidden; }
  .bar2 span { display: block; height: 100%; background: var(--accent); transition: width .2s; }
  .pbox.apps { width: min(560px, calc(100vw - 24px)); max-height: min(640px, calc(100vh - 24px)); }
  .ahead { display: flex; gap: 6px; align-items: center; }
  .ahead .input { flex: 1; min-width: 0; }
  .agrid { display: grid; grid-template-columns: repeat(auto-fill, minmax(92px, 1fr)); gap: 4px; overflow: auto; min-height: 0; }
  .atile { position: relative; }
  .aopen { position: relative; width: 100%; display: flex; flex-direction: column; align-items: center; gap: 6px; padding: 10px 4px 8px; border-radius: 12px; background: none; color: inherit; }
  .aopen:hover, .aopen:focus-visible { background: var(--bg); }
  .aopen img, .letter { width: 40px; height: 40px; border-radius: 12px; }
  .letter { display: grid; place-items: center; background: color-mix(in srgb, var(--accent) 22%, var(--bg)); font-weight: 600; font-size: 17px; }
  .al { width: 100%; font-size: 11.5px; text-align: center; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .rec { position: absolute; top: 8px; left: 8px; width: 6px; height: 6px; border-radius: 50%; background: var(--accent); }
  .apin { position: absolute; top: 2px; right: 2px; opacity: 0; }
  .atile:hover .apin, .apin:focus-visible, .apin.on { opacity: 1; }
</style>
