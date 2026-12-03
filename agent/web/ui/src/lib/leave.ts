// SPDX-License-Identifier: GPL-3.0-or-later
// Pure helpers for leave prep (leave.svelte.ts), shared with the palette (covered by test/leave.test.ts).

// leaveCmd reads a palette query as leaving: "leaving", "i'm leaving in 30", "leave in 1h", "heading out 15".
// The palette's own parseCommand already split "in 30" off as delaySec; a bare trailing number counts too.
export function leaveCmd(text: string, delaySec: number | null): { minutes: number } | null {
  const t = String(text || '').toLowerCase().replace(/[’']/g, '').trim();
  const m = /^(?:i\s*am\s+|im\s+)?(?:leave|leaving|heading out|head out|going out|off)(?:\s+(?:home|now))?(?:\s+(\d{1,4}))?$/.exec(t);
  if (!m) return null;
  const minutes = delaySec != null ? Math.round(delaySec / 60) : m[1] ? Number(m[1]) : 0;
  return minutes <= 24 * 60 ? { minutes } : null;
}
