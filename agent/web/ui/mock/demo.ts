// SPDX-License-Identifier: GPL-3.0-or-later
// The Go agent's --demo data (agent/internal/registry/demo.go, server/demo.go) as the mock serves it.
export type Dev = Record<string, any> & { id: string; name: string };

const ago = (ms: number) => new Date(Date.now() - ms).toISOString();
const min = 60000;
// tiny 2-colour album art (PNG data URIs are what the agent sends; these are 1×1 so the UI stretches them)
const ART1 = 'data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mMQ2MjwHwAEYQIKHGiI9gAAAABJRU5ErkJggg==';
const ART2 = 'data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP4H8FQDwAFhAI+PZzvPwAAAABJRU5ErkJggg==';
const PC_ACTS = ['shutdown', 'restart', 'sleep', 'hibernate', 'lock', 'logoff', 'screen_off', 'cancel', 'mute', 'volume_down', 'volume_up', 'play_pause',
  'next', 'previous', 'pause_media', 'ring', 'ring_stop', 'keep_awake_on', 'keep_awake_off', 'volume_set', 'mute_on', 'mute_off', 'screen'];

export function demo() {
  const selfId = 'a1b2c3d4e5f60718';
  const devices: Dev[] = [
    { id: selfId, name: 'Desk PC', kind: 'pc', os: 'windows', source: 'self', agent: true, online: true, host: '100.64.100.16', dns: 'desk.tail0000aa.ts.net',
      network: { type: 'ethernet', lanIp: '192.168.1.20', tailscaleIp: '100.64.100.16' }, wake: { mac: '20:00:00:00:2B:4C', broadcast: '192.168.1.255' },
      actions: PC_ACTS.filter((a) => a !== 'ring' && a !== 'ring_stop' && a !== 'screen'), volume: { level: 40, muted: false }, keepAwake: false,
      caps: ['power', 'media', 'volume'], primary: 'lock' },
    // this PC's Bluetooth devices: every paired one; ring only where it has an audio output here
    { id: 'acc:bt:F8DF15A1B2C3', name: 'WH-1000XM5', kind: 'headphones', source: 'accessory', parentId: selfId, online: true, connected: true, battery: { level: 70 },
      lastConnected: ago(0), actions: ['ring', 'ring_stop'], caps: ['ring'], primary: 'ring' },
    { id: 'acc:bt:D4F2A07B3C11', name: 'MX Master 3S', kind: 'mouse', source: 'accessory', parentId: selfId, online: true, connected: true, battery: { level: 85 },
      lastConnected: ago(0), actions: [], caps: [] },
    { id: 'acc:bt:3C000000A1F2', name: 'Xbox Wireless Controller', kind: 'controller', source: 'accessory', parentId: selfId, online: false, connected: false,
      lastConnected: ago(26 * 60 * min), actions: [], caps: [] },
    { id: '5e6f7a8b9c0d1e2f', name: 'Laptop', kind: 'laptop', os: 'windows', source: 'agent', agent: true, online: true, host: '100.64.100.42',
      battery: { level: 64, charging: true, plugged: true }, network: { type: 'wifi', ssid: 'Home', signal: 82, latencyMs: 18 },
      wake: { mac: 'F4:6B:8C:12:34:56', broadcast: '192.168.1.255' }, actions: [...PC_ACTS, 'wake'], volume: { level: 25, muted: true }, keepAwake: true,
      media: { app: 'Microsoft Edge', title: 'Lo-fi beats to code to', artist: 'Chillhop Music', state: 'paused', positionMs: 1312000, durationMs: 3600000,
        at: ago(4000), canPrev: true, canNext: true, canSeek: true, art: ART1, output: 'Speakers (Realtek(R) Audio)' } },
    { id: 'acc:bt:B8F6531A2B3C', name: 'JBL Flip 6', kind: 'speaker', source: 'accessory', parentId: '5e6f7a8b9c0d1e2f', online: false, connected: false,
      lastConnected: ago(47 * min), location: { lat: 12.9719, lon: 77.6412, accuracyM: 40, time: ago(47 * min), source: 'disconnect' }, actions: [], caps: [] },
    { id: 'ts:nNAS1CNTRL', name: 'nas', kind: 'server', os: 'linux', source: 'tailscale', online: true, host: '100.64.100.70', dns: 'nas.tail0000aa.ts.net' },
    { id: 'android-3f2a9c71d0e4b5a6', name: 'Pixel 8', kind: 'phone', os: 'android', source: 'report', online: true, host: '100.64.100.5',
      battery: { level: 81 }, network: { type: 'wifi', ssid: 'Home', signal: 90, latencyMs: 34 }, actions: ['ring', 'ring_stop', 'call', 'sms'], updatedAt: ago(40000),
      media: { app: 'YouTube Music', title: 'Hey Jude', artist: 'The Beatles', album: '1', state: 'playing', positionMs: 95000, durationMs: 431000, at: ago(40000),
        canPrev: true, canNext: true, canSeek: true, art: ART2, output: 'Galaxy Buds2 Pro' } },
    { id: 'acc:bt:A0B1C2D3E4F5', name: 'Galaxy Buds2 Pro', kind: 'earbuds', source: 'accessory', parentId: 'android-3f2a9c71d0e4b5a6', online: true, connected: true, battery: { level: 70 }, actions: ['ring', 'ring_stop'] },
    { id: 'acc:bt:E4C1F84A7C9E', name: 'Galaxy Watch6', kind: 'watch', source: 'accessory', parentId: 'android-3f2a9c71d0e4b5a6', online: true, connected: true, battery: { level: 55, charging: true }, actions: [], caps: [] },
    { id: 'acc:bt:5C6D7E8F9A0B', name: 'realme Buds Air', kind: 'earbuds', source: 'accessory', parentId: 'android-3f2a9c71d0e4b5a6', online: false, connected: false,
      lastConnected: ago(138 * min), location: { lat: 12.9352, lon: 77.6245, accuracyM: 18, time: ago(138 * min), source: 'disconnect' } },
    { id: 'android-9b1c4e7f20a35d68', name: 'Pixel', kind: 'phone', os: 'android', source: 'report', online: false, lastSeen: ago(180 * min), battery: { level: 40 },
      network: { type: 'cellular' }, actions: ['ring', 'ring_stop'] },
    { id: 'm:0a1b2c3d', name: 'Old PC', kind: 'pc', source: 'manual', online: false, host: '192.168.1.50', wake: { mac: '1C:00:00:00:22:9F', broadcast: '192.168.1.255' }, actions: ['wake'], lastSeen: ago(26 * 60 * min) },
  ];
  const t = (m: number) => ago(m * min);
  const notifs = [
    { id: 'n1', from: 'android-3f2a9c71d0e4b5a6', fromName: 'Pixel 8', time: t(2), pkg: 'com.whatsapp', app: 'WhatsApp', title: 'Mom', text: 'Dinner at 8?' },
    { id: 'n2', from: 'android-3f2a9c71d0e4b5a6', fromName: 'Pixel 8', time: t(5), pkg: 'com.google.android.calendar', app: 'Calendar', title: 'Standup in 10 min', text: '10:30 – 10:45 · Google Meet' },
    { id: 'n3', from: 'android-3f2a9c71d0e4b5a6', fromName: 'Pixel 8', time: t(9), pkg: 'in.swiggy.android', app: 'Swiggy', title: 'Your order is on the way', text: 'Ravi is 6 mins away with your order from Meghana Foods.' },
    { id: 'n4', from: 'android-3f2a9c71d0e4b5a6', fromName: 'Pixel 8', time: t(12), pkg: 'com.google.android.apps.messaging', app: 'Messages', title: 'Rahul', text: 'Cool, ₹200 each. UPI me later' },
    { id: 'n5', from: 'android-3f2a9c71d0e4b5a6', fromName: 'Pixel 8', time: t(14), pkg: 'com.google.android.apps.messaging', app: 'Messages', title: 'HDFC Bank', text: '482913 is the OTP for your txn of INR 1,249.00 at SWIGGY. Valid for 5 mins.' },
    { id: 'n6', from: 'android-3f2a9c71d0e4b5a6', fromName: 'Pixel 8', time: t(26), pkg: 'com.google.android.gm', app: 'Gmail', title: 'Priya Sharma', text: 'Q4 roadmap review · Attached the deck for tomorrow, have a look before standup?' },
    // from an AI agent through Orbit's MCP server (docs/PROTOCOL.md 40): `from` "x:orbit-mcp", the agent's name as the app
    { id: 'x1', from: 'x:orbit-mcp', fromName: 'Claude Code', time: t(3), app: 'Claude Code', title: 'Tests passed', text: '312 tests green on notes-vault' },
  ];
  const sms = [
    { threadId: '31', address: '+91 99000 54321', name: 'Rahul', messages: [
      { body: 'Cool, ₹200 each. UPI me later', time: t(12), inbound: true }, { body: 'I’m in. Bringing Arjun too', time: t(35), inbound: false },
      { body: 'Bro, football tonight at 9? Booking the turf', time: t(41), inbound: true }] },
    { threadId: '12', address: '+91 98450 12345', name: 'Mom', messages: [{ body: 'Dinner at 8? Making your favourite paneer', time: t(2), inbound: true }] },
  ];
  const contacts = [
    { id: '1', name: 'Mom', starred: true, numbers: [{ number: '+91 98450 12345', label: 'mobile' }] },
    { id: '2', name: 'Dad', starred: true, numbers: [{ number: '+91 98450 67890', label: 'mobile' }] },
    { id: '3', name: 'Rahul Verma', starred: true, numbers: [{ number: '+91 99000 54321', label: 'mobile' }] },
    { id: '4', name: 'Priya Sharma', numbers: [{ number: '+91 98860 11223', label: 'mobile' }, { number: '+91 80 4718 2200', label: 'work' }] },
  ];
  const permNames = ['power', 'media', 'ring', 'wake', 'notify', 'clipboard', 'files', 'telephony', 'location', 'scenes', 'relay', 'screen_view', 'screen_control', 'commands', 'bridge', 'mic', 'listen'];
  const all = (v: string) => Object.fromEntries(permNames.map((p) => [p, ['screen_view', 'screen_control', 'commands', 'bridge', 'mic', 'listen'].includes(p) ? 'ask' : v]));
  const paired = [
    { id: 'android-3f2a9c71d0e4b5a6', name: 'Pixel 8', kind: 'phone', os: 'android', agent: false, perms: { ...all('allow'), relay: 'deny' }, pairedAt: ago(47 * 864e5), lastSeen: ago(40000) },
    { id: '5e6f7a8b9c0d1e2f', name: 'Laptop', kind: 'laptop', os: 'windows', agent: true, mutual: true, perms: all('allow'), pairedAt: ago(112 * 864e5), lastSeen: ago(4000) },
    { id: 'android-9b1c4e7f20a35d68', name: 'Pixel', kind: 'phone', os: 'android', agent: false, perms: { ...all('allow'), telephony: 'ask', files: 'ask', location: 'deny', relay: 'deny' }, pairedAt: ago(9 * 864e5), lastSeen: ago(3 * 3600e3) },
  ];
  return {
    selfId, devices, notifs, sms, contacts, paired, permNames,
    scenes: [
      { id: 's:9c1d', name: 'Goodnight', icon: 'moon', steps: [{ deviceId: '5e6f7a8b9c0d1e2f', action: 'shutdown', delaySec: 60 }, { deviceId: selfId, action: 'sleep' }] },
      { id: 's:4e2a', name: 'Movie', icon: 'film', steps: [{ deviceId: selfId, action: 'volume_set', value: 60 }, { deviceId: selfId, action: 'keep_awake_on' }] },
    ],
    config: { id: selfId, name: 'Desk PC', kind: 'pc', autostart: true, lanAuto: true, leftHomeNotice: false, lan: { enabled: false, port: 17801, networks: [], anyNetwork: false, full: false }, lanPrompt: !!process.env.ORBIT_LAN_PROMPT, labs: { screen: false }, modules: { calls: true, notifications: true, remote: true }, lock: { mode: 'off' },
      island: { media: true, thisPc: true, snoozeUntil: null, snoozedDevices: [], pos: null, hideAfter: 10, callHideAfter: 0, bar: true, reveal: true, popUp: true }, sync: { media: false, dnd: false } } as Record<string, any>,
    // phone ↔ PC media (PROTOCOL 29.3): this PC has VB-CABLE (ORBIT_NO_CABLE=1 shows the install hint) and loopback
    link: { cable: process.env.ORBIT_NO_CABLE ? '' : 'CABLE Input', loopback: true } as { cable: string; loopback: boolean },
    links: {} as Record<string, Record<string, { on: boolean; waiting: boolean; since?: string; error?: string; low?: boolean }>>,
    photos: undefined as any[] | undefined, // PROTOCOL 45 (plugin.ts makes them on first use)
    // the mock's camera: config records only (no H.264), so the viewer shows its controls and "Waiting for the picture"
    camera: { codec: 'avc1.42e01f', w: 1280, h: 720, fps: 30, kbps: 2500, encoder: 'c2.android.avc.encoder', hw: true, facing: 'back', torch: false, rotation: 90, torchAvailable: true } as Record<string, any>,
    shots: { on: true, clipboard: true, save: true, folder: 'C:\\Users\\you\\Pictures\\Orbit Screenshots', defaultFolder: 'C:\\Users\\you\\Pictures\\Orbit Screenshots' },
    // PROTOCOL 31: this PC's screenshots → your phones and PCs (status / error per target id), and the latest one received here
    pcShots: { on: false, targets: [] as string[], clipboard: true, folders: ['C:\\Users\\you\\Pictures\\Screenshots'],
      status: {} as Record<string, string>, error: {} as Record<string, string> },
    latestShot: { name: 'Screenshot_20261105-013210.png', path: 'C:\\Users\\you\\Pictures\\Orbit Screenshots\\Screenshot_20261105-013210.png', from: 'Pixel 8', at: new Date(Date.now() - 5 * 60000).toISOString() },
    call: null as any,
    timers: {} as Record<string, ReturnType<typeof setTimeout>>,
  };
}

// First-run setup (docs/ONBOARDING.md 2, 3): GET /api/setup, POST /api/setup/fix/{fix}, POST /api/setup/test,
// GET/POST /api/pair/tailnet. Windows by default (ORBIT_MOCK_MAC=1: macOS, ORBIT_MOCK_SETUP=linux: the old welcome,
// ORBIT_MOCK_SETUP=404: an agent without the setup API). The firewall row's fix flips it to ok after a "UAC" second;
// a pair offer to the unpaired phone pairs it 2 s later. changed() republishes the devices.
type St = ReturnType<typeof demo>;
export function setupMock(st: St, changed: () => void) {
  const mac = !!process.env.ORBIT_MOCK_MAC, mode = process.env.ORBIT_MOCK_SETUP || '';
  const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms));
  const on = { firewall: false, lan: false, autostart: false, screen: false };
  const S24 = { id: 'android-77a0c4e19b2d3f58', name: 'Galaxy S24', host: 'galaxy-s24', ip: '100.64.100.9' };
  const isPaired = (ip: string) => ip === '100.64.100.5' || (ip === S24.ip && st.paired.some((p) => p.id === S24.id));
  const checks = () => [
    { id: 'tailscale.installed', group: 'tailscale', title: 'Tailscale is installed', detail: 'Version 1.88.3', state: 'ok' },
    { id: 'tailscale.running', group: 'tailscale', title: 'Tailscale is running', detail: 'Connected', state: 'ok' },
    { id: 'tailscale.login', group: 'tailscale', title: 'Signed in', detail: 'alex@example.com · tail0000aa.ts.net', state: 'ok' },
    { id: 'tailscale.address', group: 'tailscale', title: 'This ' + (mac ? 'Mac' : 'PC') + ' has a Tailscale address', detail: '100.64.100.16 · desk.tail0000aa.ts.net', state: 'ok' },
    mac
      ? { id: 'firewall', group: 'network', title: 'Firewall lets Orbit in', detail: on.firewall ? 'Orbit is allowed' : 'The firewall blocks incoming connections to Orbit', state: on.firewall ? 'ok' : 'bad',
        fix: { id: on.firewall ? '' : 'firewall.open', label: 'Open Firewall settings' } }
      : { id: 'firewall', group: 'network', title: 'Firewall lets Orbit in', detail: on.firewall ? 'Inbound rule for TCP 17800 · Private, Tailscale' : 'No inbound rule for Orbit on TCP 17800', state: on.firewall ? 'ok' : 'bad',
        ...(on.firewall ? {} : { fix: { id: 'firewall.allow', label: 'Allow' } }) },
    { id: 'listen.tailscale', group: 'network', title: 'Reachable over Tailscale', detail: on.firewall ? 'http://100.64.100.16:17800 answers' : 'Answers here, but the firewall may block other devices', state: on.firewall ? 'ok' : 'warn',
      ...(on.firewall ? {} : { fix: { id: 'listen.restart', label: 'Restart listener' } }) },
    { id: 'lan', group: 'network', title: 'Home network', detail: on.lan ? 'Listening on 192.168.1.20:17800' : 'Off: phones reach Orbit over Tailscale only', state: on.lan ? 'ok' : 'warn', optional: true,
      ...(on.lan ? {} : { fix: { id: 'lan.on', label: 'Turn on' } }) },
    ...(mac ? [
      { id: 'os.accessibility', group: 'permissions', title: 'Accessibility', detail: 'Lock this Mac exactly and control it from your other devices', state: 'ok' },
      { id: 'os.screen', group: 'permissions', title: 'Screen & System Audio Recording', detail: 'View this Mac’s screen and take screenshots', state: on.screen ? 'ok' : 'bad',
        ...(on.screen ? {} : { fix: { id: 'os.screen', label: 'Open Settings' } }) },
    ] : []),
    { id: 'autostart', group: 'permissions', title: mac ? 'Open at Login' : 'Start with Windows', detail: on.autostart ? 'Orbit starts with the computer' : 'Orbit only runs once you open it', state: on.autostart ? 'ok' : 'bad',
      ...(on.autostart ? {} : { fix: { id: 'autostart.on', label: 'Turn on' } }) },
    { id: 'phone.paired', group: 'phone', title: 'A phone is paired', detail: st.paired.filter((p) => p.kind === 'phone').map((p) => p.name).join(', ') || 'No phone yet',
      state: st.paired.some((p) => p.kind === 'phone') ? 'ok' : 'bad' },
  ];
  const phones = () => [
    { name: 'Pixel 8', host: 'pixel-8', ip: '100.64.100.5', os: 'android', online: true, paired: isPaired('100.64.100.5') },
    { name: S24.name, host: S24.host, ip: S24.ip, os: 'android', online: true, paired: isPaired(S24.ip) },
  ];
  return async (p: string, m: string, b: any): Promise<[number, unknown] | null> => {
    if (!p.startsWith('/api/setup') && p !== '/api/pair/tailnet') return null;
    if (mode === '404') return [404, { error: 'not found' }];
    if (p === '/api/setup' && m === 'GET') { await sleep(300); return [200, { platform: mode || (mac ? 'darwin' : 'windows'), checks: checks() }]; }
    const fx = /^\/api\/setup\/fix\/([^/]+)$/.exec(p);
    if (fx && m === 'POST') {
      const f = decodeURIComponent(fx[1]);
      await sleep(f === 'firewall.allow' ? 1200 : 400);
      if (f === 'firewall.allow' || f === 'listen.restart') on.firewall = true;
      else if (f === 'firewall.open') setTimeout(() => (on.firewall = true), 5000); // the user flips it in System Settings
      else if (f === 'os.screen') setTimeout(() => (on.screen = true), 5000);
      else if (f === 'lan.on') on.lan = true;
      else if (f === 'autostart.on') on.autostart = true;
      else if (!['tailscale.install', 'tailscale.open', 'tailscale.login'].includes(f)) return [200, { ok: false, error: `Unknown fix “${f}”` }];
      return [200, { ok: true, checks: checks() }];
    }
    if (p === '/api/setup/test' && m === 'POST') {
      await sleep(1600);
      const s24 = st.paired.some((x) => x.id === S24.id);
      return [200, { results: [
        { id: 'android-3f2a9c71d0e4b5a6', name: 'Pixel 8', ip: '100.64.100.5', kind: 'phone', paired: true, ok: true, ms: 12, via: 'direct' },
        { id: '5e6f7a8b9c0d1e2f', name: 'Laptop', ip: '100.64.100.42', kind: 'pc', paired: true, ok: true, ms: 84, via: 'relay' },
        { id: 'android-9b1c4e7f20a35d68', name: 'Pixel', ip: '100.64.100.31', kind: 'phone', paired: true, ok: false, error: 'no answer in 3 s' },
        s24 ? { id: S24.id, name: S24.name, ip: S24.ip, kind: 'phone', paired: true, ok: true, ms: 23, via: 'direct' }
          : { name: S24.name, ip: S24.ip, kind: 'phone', paired: false, ok: false, error: 'Orbit isn’t open on that phone' },
      ] }];
    }
    if (p === '/api/pair/tailnet' && m === 'GET') return [200, { phones: phones() }];
    if (p === '/api/pair/tailnet' && m === 'POST') {
      if (!phones().some((x) => x.ip === b?.ip)) return [400, { error: 'not a phone on your tailnet' }];
      await sleep(700);
      if (b.ip === S24.ip && !st.paired.some((x) => x.id === S24.id)) setTimeout(() => {
        st.paired.push({ id: S24.id, name: S24.name, kind: 'phone', os: 'android', agent: false, perms: { ...st.paired[0].perms }, pairedAt: new Date().toISOString(), lastSeen: new Date().toISOString() } as St['paired'][number]);
        st.devices.push({ id: S24.id, name: S24.name, kind: 'phone', os: 'android', source: 'report', online: true, host: S24.ip, battery: { level: 66 }, network: { type: 'wifi', ssid: 'Home' }, actions: ['ring', 'ring_stop'], updatedAt: new Date().toISOString() });
        changed();
      }, 2000);
      return [200, { ok: true }];
    }
    return [405, { error: 'method not allowed' }];
  };
}
