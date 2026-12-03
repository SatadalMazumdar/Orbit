// SPDX-License-Identifier: GPL-3.0-or-later
// The live store's per-device maps (optimistic overrides, ringing) are keyed by device ids from other machines.
import { expect, test } from 'vitest';
import { devices, extra, live } from '../src/lib/store.svelte';
import { devActions } from '../src/lib/palette';
import type { Device } from '../src/lib/types';

test('devices() survives device ids named like Object.prototype keys', () => {
  live.devices = ['constructor', '__proto__', 'toString', 'hasOwnProperty'].map((id) => ({ id, name: id }) as Device);
  expect(devices().map((d) => d.id)).toEqual(['constructor', '__proto__', 'toString', 'hasOwnProperty']);
  live.devices = [];
});

test('a prototype-named device is not shown as ringing', () => {
  const d = { id: 'constructor', name: 'x', kind: 'phone', online: true, actions: ['ring'] } as unknown as Device;
  expect(devActions(d, 'self', extra.ringing)).not.toContain('ring_stop');
});
