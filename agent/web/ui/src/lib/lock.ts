// SPDX-License-Identifier: GPL-3.0-or-later
// App lock unlocking (PROTOCOL 19.4), shared by the lock screen (components/LockScreen.svelte) and the quick
// launcher window (components/Launcher.svelte, PROTOCOL 23.4), which has a session — and so a lock — of its own:
//   PIN    POST /api/app/unlock {pin}                       → {ok, mustChangePin?}; 401 wrong, 429 wait, 409 "use Hello"
//   Hello  POST /api/app/hello → {nonce}, then /api/app/unlock {hello:true, nonce} (the system prompt, up to 5 min)
// Both are raw (no session hooks): the caller words the failure. Covered by test/lock.test.ts.
import { post, type ApiError } from './api';
import { parseWait, pinShaped } from './core';

export type Unlock =
  | { ok: true; mustChangePin: boolean }
  // dead: the session is gone (only a fresh window helps); wait: ms to wait before the next PIN (429);
  // hello: the PIN was refused because Hello / Touch ID unlocks Orbit (ask for that); noHello: Hello can't be used here
  | { ok: false; msg: string; dead?: boolean; wait?: number; hello?: boolean; noHello?: boolean };

const gone = (x: ApiError) => x.status === 401 && x.message === 'unauthorized';

// unlockPin: unlock this window's session with a PIN.
export async function unlockPin(pin: string): Promise<Unlock> {
  const p = String(pin || '').trim();
  if (!pinShaped(p)) return { ok: false, msg: 'Enter your PIN (digits only).' };
  try {
    const r = await post<{ mustChangePin?: boolean }>('/api/app/unlock', { pin: p }, { timeout: 20000, raw: true });
    return { ok: true, mustChangePin: !!r?.mustChangePin };
  } catch (e) {
    const x = e as ApiError;
    if (gone(x)) return { ok: false, msg: x.message, dead: true };
    if (x.status === 429) return { ok: false, msg: x.message, wait: Math.max(1, parseWait(x.message)) * 1000 };
    if (x.status === 409 && /Hello|Touch ID/.test(x.message)) return { ok: false, msg: x.message, hello: true };
    return { ok: false, msg: x.message };
  }
}

// unlockHello: unlock this window's session with Windows Hello / Touch ID (the agent raises the system prompt).
export async function unlockHello(): Promise<Unlock> {
  try {
    const { nonce } = await post<{ nonce: string }>('/api/app/hello', {}, { raw: true });
    const r = await post<{ mustChangePin?: boolean }>('/api/app/unlock', { hello: true, nonce }, { timeout: 300000, raw: true });
    return { ok: true, mustChangePin: !!r?.mustChangePin };
  } catch (e) {
    const x = e as ApiError;
    if (gone(x)) return { ok: false, msg: x.message, dead: true };
    return { ok: false, msg: x.message, noHello: x.status === 409 && !/already/i.test(x.message) };
  }
}
