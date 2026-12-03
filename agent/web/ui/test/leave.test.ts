// SPDX-License-Identifier: GPL-3.0-or-later
import { describe, expect, it } from 'vitest';
import { leaveCmd } from '../src/lib/leave';
import { parseCommand } from '../src/lib/core';

const q = (s: string) => { const c = parseCommand(s); return leaveCmd(c.text, c.delaySec); };

describe('leaveCmd', () => {
  it('reads leaving commands', () => {
    expect(q("I'm leaving in 30")).toEqual({ minutes: 30 });
    expect(q('leaving')).toEqual({ minutes: 0 });
    expect(q('leave in 1h')).toEqual({ minutes: 60 });
    expect(q('heading out 15')).toEqual({ minutes: 15 });
    expect(q('i am leaving now')).toEqual({ minutes: 0 });
  });
  it('ignores the rest', () => {
    expect(q('lock laptop')).toBeNull();
    expect(q('leaves review')).toBeNull();
  });
});
