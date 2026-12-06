// SPDX-License-Identifier: GPL-3.0-or-later
// Settings categories and the search index (Settings.svelte). One category shows at a time: a sidebar on a wide
// window, a list you open on a narrow one. Every row of every category has an item here, so search finds it. Deep links (ui.sheetArg, "settings:<anchor>") name a category or a row
// inside one; catOf maps either to its category.

export interface SettingsHost { mac: boolean; Here: string; login: string; hello: string }

export interface SettingsCat { id: string; label: string; icon: string; group: string; words: string }

// A setting the search finds. anchor = the row's element id without "s-"; none opens the category at its top.
export interface SettingsItem { cat: string; label: string; anchor?: string; words?: string }

// The sidebar's groups in order, by what people come to do; '' and 'end' have no heading (About sits apart at the end).
export const GROUPS: { id: string; label: string }[] = [
  { id: '', label: '' }, { id: 'privacy', label: 'Privacy & security' }, { id: 'devices', label: 'Devices' },
  { id: 'alerts', label: 'Notifications & calls' }, { id: 'features', label: 'Features' }, { id: 'advanced', label: 'Advanced' }, { id: 'end', label: '' },
];

// Ids are deep links too ("settings:modules"), so an old id keeps its meaning when the label changes.
export const CATS: SettingsCat[] = [
  { id: 'general', label: 'General', icon: 'settings', group: '', words: 'this pc this mac computer' },
  { id: 'look', label: 'Appearance', icon: 'sun', group: '', words: 'look theme colour color' },
  { id: 'privacy', label: 'Privacy mode & pause', icon: 'hide', group: 'privacy', words: 'private screen share sharing presenting meeting pause break' },
  { id: 'lock', label: 'App lock', icon: 'lock', group: 'privacy', words: 'security' },
  { id: 'perms', label: 'Permissions', icon: 'shield', group: 'privacy', words: 'privacy access allow' },
  { id: 'pair', label: 'Pair a device', icon: 'qr', group: 'devices', words: 'add new phone' },
  { id: 'paired', label: 'Paired devices', icon: 'link', group: 'devices', words: 'trust unpair' },
  { id: 'screen', label: 'Screen sharing', icon: 'monitor', group: 'devices', words: 'screen view control remote desktop' },
  { id: 'modules', label: 'Calls & notifications', icon: 'bell', group: 'alerts', words: 'modules features phone' },
  { id: 'focus', label: 'Focus', icon: 'moon', group: 'alerts', words: 'do not disturb dnd quiet' },
  { id: 'island', label: 'Island', icon: 'app_window', group: 'features', words: 'media island notch' },
  { id: 'sync', label: 'Sync & automation', icon: 'swap', group: 'features', words: 'rules triggers' },
  { id: 'leave', label: 'Leaving', icon: 'map_pin', group: 'features', words: 'leave leaving trip travel checklist battery charge going out calendar' },
  { id: 'clips', label: 'Clipboard & screenshots', icon: 'clipboard', group: 'features', words: 'copy paste' },
  { id: 'notes', label: 'Notes', icon: 'note', group: 'features', words: 'vault obsidian markdown files databases' },
  { id: 'ai', label: 'AI agents', icon: 'sparkles', group: 'features', words: 'mcp claude codex ai' },
  { id: 'conn', label: 'Connections', icon: 'wifi', group: 'advanced', words: 'network' },
  { id: 'integrations', label: 'Integrations', icon: 'puzzle', group: 'advanced', words: 'home assistant developer mqtt' },
  { id: 'labs', label: 'Labs', icon: 'sparkles', group: 'advanced', words: 'experimental' },
  { id: 'about', label: 'About', icon: 'help', group: 'end', words: 'version' },
];

export const DEFAULT_CAT = 'general';

export function settingsItems(h: SettingsHost): SettingsItem[] {
  const os = h.mac ? 'macOS' : 'Windows';
  return [
    { cat: 'general', label: 'Name', anchor: 'name', words: 'rename' },
    { cat: 'general', label: 'Type', anchor: 'type', words: 'pc laptop kind' },
    { cat: 'general', label: h.login, anchor: 'login', words: 'autostart startup boot login' },
    { cat: 'general', label: 'Quick search', anchor: 'quick', words: 'hotkey shortcut launcher global keyboard' },
    { cat: 'look', label: 'Theme', anchor: 'theme', words: 'dark light system mode' },
    { cat: 'look', label: 'Colour', anchor: 'colour', words: 'color accent palette' },
    { cat: 'privacy', label: 'Privacy mode', anchor: 'privacy-mode', words: 'private hide notifications texts sms codes clipboard previews island presenting' },
    { cat: 'privacy', label: 'Turn on while I share my screen', anchor: 'privacy-auto', words: 'automatic auto screen share sharing zoom teams meet presenting' },
    { cat: 'privacy', label: 'Pause Orbit', anchor: 'pause', words: 'pause break off stop resume hours' },
    { cat: 'privacy', label: 'Show the island in screen shares', anchor: 'i-share', words: 'hide island screen share sharing screenshots' },
    { cat: 'lock', label: 'Lock Orbit', anchor: 'lock', words: `pin password ${h.hello}` },
    { cat: 'perms', label: 'Permissions', words: 'allow ask deny accessibility screen recording microphone notifications' },
    { cat: 'pair', label: 'Pairing code', anchor: 'pair', words: 'qr code phone tablet scan' },
    { cat: 'pair', label: 'Other PCs on your tailnet', anchor: 'agents', words: 'pc mac computer tailscale' },
    { cat: 'paired', label: 'Paired devices', anchor: 'paired', words: 'unpair remove rename label' },
    { cat: 'paired', label: 'Trust level', anchor: 'paired', words: 'trust full control ask' },
    { cat: 'paired', label: 'Hidden devices', anchor: 'hidden', words: 'hidden unhide show' },
    { cat: 'screen', label: 'Screen view and control', anchor: 'screen-view', words: 'screen share remote desktop labs' },
    { cat: 'screen', label: 'Admin mode', anchor: 'screen-admin', words: 'administrator admin uac elevated prompts' },
    { cat: 'modules', label: 'Calls', anchor: 'm-calls', words: 'phone call answer sms text reply' },
    { cat: 'modules', label: 'Notifications', anchor: 'm-notifs', words: 'mirror sms' },
    { cat: 'modules', label: 'Remote', anchor: 'm-remote', words: 'trackpad keyboard mouse' },
    { cat: 'modules', label: 'Notifications from other devices', anchor: 'popups-inorbit', words: 'in orbit only popup toast banner island hide keep inside phone' },
    { cat: 'modules', label: `Pop up in ${os}`, anchor: 'popups', words: 'popup toast banner important' },
    { cat: 'modules', label: 'Apps allowed to pop up', anchor: 'popups-apps', words: 'allow allowlist approved always popup toast' },
    { cat: 'modules', label: 'Quiet hours for phone notifications', anchor: 'popups-quiet', words: 'do not disturb dnd night sleep schedule silence popup toast' },
    { cat: 'modules', label: 'Pause phone notifications', anchor: 'popups-pause', words: 'snooze quiet mute silence hour tomorrow popup toast' },
    { cat: 'focus', label: 'Calls during focus', anchor: 'f-calls', words: 'starred contacts repeat callers' },
    { cat: 'focus', label: 'Apps allowed during focus', anchor: 'f-apps', words: 'allow quiet' },
    { cat: 'island', label: 'Media island', anchor: 'i-media', words: 'now playing music song' },
    { cat: 'island', label: 'Hide after', anchor: 'i-hide', words: 'tuck timeout' },
    { cat: 'island', label: 'Snooze', anchor: 'i-snooze', words: 'pause hide' },
    { cat: 'island', label: 'Layout', anchor: 'i-layout', words: 'look style minimal compact classic' },
    { cat: 'island', label: 'Width', anchor: 'i-width', words: 'wide narrow size' },
    { cat: 'island', label: 'Shortcuts on the island', anchor: 'i-shortcuts', words: 'buttons floating' },
    { cat: 'island', label: 'Battery ring', anchor: 'i-batt', words: 'battery level taskbar tray' },
    { cat: 'island', label: 'Bar while tucked away', anchor: 'i-bar', words: 'tucked edge strip' },
    { cat: 'island', label: 'Position', anchor: 'i-place', words: 'placement edge top notch centre center drag reset' },
    { cat: 'island', label: 'Call island', anchor: 'i-calls', words: 'calls fold' },
    { cat: 'island', label: 'Order tracking', anchor: 'i-orders', words: 'delivery food grocery parcel zomato swiggy blinkit zepto amazon' },
    { cat: 'island', label: 'Timer pill', anchor: 'i-timer', words: 'pomodoro countdown' },
    { cat: 'island', label: 'Meeting reminders', anchor: 'i-meet', words: 'calendar meeting join' },
    { cat: 'island', label: 'Wake me before meetings', anchor: 'i-wake', words: 'calendar meeting call ready idle work' },
    { cat: 'sync', label: 'Sync media across devices', anchor: 'y-media', words: 'pause play music' },
    { cat: 'sync', label: 'Sync Do Not Disturb', anchor: 'y-dnd', words: 'dnd quiet' },
    { cat: 'sync', label: 'Smart triggers', anchor: 'triggers', words: 'rules automation automate bedtime leave home battery' },
    { cat: 'leave', label: 'Try leaving now', anchor: 'leave-try', words: 'test start' },
    { cat: 'leave', label: 'Leaving checklist', anchor: 'leave-list', words: 'charge battery items list' },
    { cat: 'leave', label: 'Plan from calendar events', anchor: 'leave-cal', words: 'calendar words early' },
    { cat: 'clips', label: 'Clipboard history', anchor: 'clips', words: 'clips copy paste' },
    { cat: 'clips', label: 'Copied images', anchor: 'clip-images', words: 'image picture screenshot' },
    { cat: 'clips', label: 'Show codes on the island', anchor: 'clip-codes', words: 'otp one-time code sms 2fa' },
    { cat: 'clips', label: `Screenshots from ${h.Here}`, anchor: 'pcshots', words: 'screenshot send' },
    { cat: 'clips', label: 'Screenshots from phones', anchor: 'shots', words: 'screenshot folder' },
    { cat: 'notes', label: 'Vault folder', anchor: 'n-dir', words: 'notes folder location obsidian documents' },
    { cat: 'notes', label: 'Google Drive', anchor: 'n-drive', words: 'notes drive backup cloud' },
    { cat: 'notes', label: 'Sync notes with my PCs', anchor: 'n-sync', words: 'notes vault sync files share' },
    { cat: 'ai', label: 'Connect an agent', anchor: 'n-ai', words: 'mcp claude codex agents notes databases setup' },
    { cat: 'ai', label: 'Orbit MCP connection', anchor: 'n-link', words: 'mcp agents allow revoke token connect claude codex' },
    { cat: 'ai', label: 'Agents on other machines', anchor: 'n-remote', words: 'remote server vm cloud laptop raspberry pi ssh tailscale agent-pair mcp claude codex agents' },
    { cat: 'ai', label: 'At my PC or away', anchor: 'n-presence', words: 'presence desk benchmark wifi bluetooth idle here' },
    { cat: 'ai', label: 'Questions from AI agents', anchor: 'n-questions', words: 'ask questions agents mcp claude codex forge' },
    { cat: 'ai', label: 'Agents can call me', anchor: 'n-calls', words: 'call ring phone agents' },
    { cat: 'ai', label: 'Ring through Silent', anchor: 'n-priority', words: 'priority break through silent do not disturb dnd' },
    { cat: 'ai', label: 'Alarm mode', anchor: 'n-bypass', words: 'alarm bypass repeat' },
    { cat: 'ai', label: 'Open alerts and calls over everything', anchor: 'n-fullpage', words: 'full page alert call window interrupt agents mcp' },
    { cat: 'ai', label: 'Quiet hours for AI agents', anchor: 'n-quiet', words: 'do not disturb dnd night sleep schedule silence agents mcp claude codex' },
    { cat: 'ai', label: 'Pause AI agents', anchor: 'n-pause', words: 'snooze quiet mute silence hour tomorrow agents mcp claude codex' },
    { cat: 'ai', label: 'Priority calls get through quiet time', anchor: 'n-quiet-priority', words: 'priority emergency sleep night quiet gaming calls agents' },
    { cat: 'ai', label: 'Gaming mode', anchor: 'n-gaming', words: 'game gaming play steam full screen silent quiet agents calls mcp' },
    { cat: 'ai', label: 'Gaming mode during full-screen games', anchor: 'n-gaming-auto', words: 'game gaming automatic full screen agents' },
    { cat: 'ai', label: 'Muted agents', anchor: 'n-muted', words: 'mute silence block quiet agents mcp claude codex' },
    { cat: 'conn', label: 'Tailscale', anchor: 'c-ts', words: 'vpn tailnet' },
    { cat: 'conn', label: 'Home network', anchor: 'c-lan', words: 'lan wifi local' },
    { cat: 'conn', label: 'Use the home network automatically', anchor: 'c-auto', words: 'lan wifi local fallback' },
    { cat: 'conn', label: 'Full access on the home network', anchor: 'c-full', words: 'lan wifi trusted permissions everything' },
    { cat: 'conn', label: 'Trust this network', anchor: 'c-trust', words: 'lan wifi trusted home' },
    { cat: 'conn', label: 'Tell me when a device leaves home', anchor: 'c-left', words: 'left behind wifi away notice' },
    { cat: 'integrations', label: 'Home Assistant', anchor: 'ha', words: 'mqtt broker smart home power actions' },
    { cat: 'integrations', label: 'Share local ports', anchor: 'dev', words: 'developer dev server localhost port' },
    { cat: 'integrations', label: 'Tell my phones when a download finishes', anchor: 'dev-downloads', words: 'downloads watch finished' },
    { cat: 'labs', label: 'iPhone push', anchor: 'labs-iospush', words: 'ios iphone apns push relay notifications' },
    { cat: 'about', label: 'Updates', anchor: 'version', words: 'update version' },
    { cat: 'about', label: 'Tour and what’s new', anchor: 'guide', words: 'tour quick start changelog help' },
    { cat: 'about', label: 'Run setup again', anchor: 'setup', words: 'onboarding firewall check' },
    { cat: 'about', label: 'Keyboard shortcuts', anchor: 'keys', words: 'keys hotkeys' },
    { cat: 'about', label: 'Log', anchor: 'log', words: 'log file port' },
  ];
}

// Deep-link anchors that name no category and no search item (the old one-page sections). Rows that moved keep
// their anchors in the items above (s-i-share is in Privacy now, the n-* agent rows in AI agents), so catOf follows.
const ANCHOR_CAT: Record<string, string> = { pc: 'general' };

// catOf: the category a deep link opens; '' when it names nothing.
export function catOf(anchor: string, items: SettingsItem[] = []): string {
  if (!anchor) return '';
  if (CATS.some((c) => c.id === anchor)) return anchor;
  return ANCHOR_CAT[anchor] || items.find((i) => i.anchor === anchor)?.cat || '';
}

const words = (s: string) => s.toLowerCase().replace(/[’']/g, '').split(/[^a-z0-9]+/).filter(Boolean);

// Every query word must start a word of the setting, its category, or their keywords: "dark" finds Theme,
// "pin" finds App lock, "scr rec" finds Permissions.
const hits = (q: string[], hay: string) => { const w = words(hay); return q.every((x) => w.some((y) => y.startsWith(x))); };

export interface SettingsHit { cat: SettingsCat; items: SettingsItem[] }

export function searchSettings(query: string, items: SettingsItem[]): SettingsHit[] {
  const q = words(query);
  if (!q.length) return [];
  const out: SettingsHit[] = [];
  for (const cat of CATS) {
    const found = items.filter((i) => i.cat === cat.id && hits(q, `${i.label} ${i.words || ''} ${cat.label}`));
    if (found.length || hits(q, `${cat.label} ${cat.words}`)) out.push({ cat, items: found });
  }
  return out;
}

// trustedWith is the trusted network list after "Trust this network" (PROTOCOL 20.1): net added once, and the
// entries macOS / Linux versions before 4.9 stored (adapter names such as en0, wlan0: GET /api/connections
// lan.legacy) dropped, since they name no network and match none.
export function trustedWith(networks: string[] | undefined, net: string, legacy: string[] | undefined): string[] {
  const old = new Set(legacy || []);
  return [...(networks || []).filter((x) => x !== net && !old.has(x)), net];
}
