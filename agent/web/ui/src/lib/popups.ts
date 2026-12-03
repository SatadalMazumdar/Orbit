// SPDX-License-Identifier: GPL-3.0-or-later
// Pop-ups (PROTOCOL 33): which phone notifications also show in the system's own list. The pure parts, shared by
// Settings (the rows) and the Notifications drawer ("Allow pop-ups from <app>").
import type { Quiet } from './types';

export type PopupMode = 'important' | 'all' | 'none';

// inOrbitOnly: "Notifications from other devices: In Orbit only". apps is one list: "Always pop up" in important,
// the allowlist in In Orbit only.
export interface Popups { mode: PopupMode; apps: string[]; quiet?: Quiet; inOrbitOnly: boolean }

export const MAX_POPUP_APPS = 64; // the agent's config.MaxPopupApps

// The phones' text message apps: In Orbit only still pops their notifications up (texts always do), like the agent.
export const SMS_APPS = /^(com\.google\.android\.apps\.messaging|com\.samsung\.android\.messaging|com\.android\.mms|com\.android\.messaging)$/;

// popupsOf: config.popups with its defaults; junk becomes the defaults.
export function popupsOf(raw: unknown): Popups {
  const p = (raw && typeof raw === 'object' ? raw : {}) as Record<string, unknown>;
  const mode: PopupMode = p.mode === 'all' || p.mode === 'none' ? p.mode : 'important';
  const apps = Array.isArray(p.apps) ? p.apps.filter((a): a is string => typeof a === 'string' && a !== '') : [];
  return { mode, apps, quiet: p.quiet as Quiet | undefined, inOrbitOnly: p.inOrbitOnly === true };
}

// canAllowPopups: the drawer offers "Allow pop-ups from <app>" for a phone app's notification, only in In Orbit
// only and when the app doesn't pop up anyway (allowed already, or a text app).
export function canAllowPopups(p: Popups, pkg: string | undefined): boolean {
  return p.inOrbitOnly && !!pkg && !p.apps.includes(pkg) && !SMS_APPS.test(pkg);
}

// withPopupApp: apps with pkg added; null when the list is full.
export function withPopupApp(p: Popups, pkg: string): string[] | null {
  if (p.apps.includes(pkg)) return p.apps;
  return p.apps.length >= MAX_POPUP_APPS ? null : [...p.apps, pkg];
}
