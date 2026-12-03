// SPDX-License-Identifier: GPL-3.0-or-later
// PROTOCOL 47: a phone notification's buttons in the notification centre.
import { describe, expect, test } from 'vitest';
import { notifButtons, notifRow } from '../src/lib/core';

describe('notifButtons', () => {
  const reply = { index: 0, title: 'Reply', reply: true, hint: 'reply' };
  const read = { index: 1, title: 'Mark as read', hint: 'mark_read' };
  test('one reply box, the plain buttons beside it', () => {
    expect(notifButtons({ actions: [read, reply] })).toEqual({ reply, buttons: [read] });
  });
  test('prefers the button the app calls reply', () => {
    const other = { index: 2, title: 'Answer', reply: true };
    expect(notifButtons({ actions: [other, reply] }).reply).toEqual(reply);
    expect(notifButtons({ actions: [other] }).reply).toEqual(other);
  });
  test('an SMS item keeps its conversation reply instead', () => {
    expect(notifButtons({ actions: [reply, read] }, true)).toEqual({ reply: null, buttons: [read] });
  });
  test('no or malformed actions', () => {
    expect(notifButtons(null)).toEqual({ reply: null, buttons: [] });
    expect(notifButtons({ actions: 'x' })).toEqual({ reply: null, buttons: [] });
    expect(notifButtons({ actions: [null, 3, { index: '1', title: 'x' }, { index: 1, title: '  ' }, { index: 1.5, title: 'y' }, read] }))
      .toEqual({ reply: null, buttons: [read] });
  });
});

describe('notifRow', () => {
  test('stays the same when the phone updates the notification', () => {
    expect(notifRow({ id: 'a', from: 'p1', key: 'k' })).toBe(notifRow({ id: 'b', from: 'p1', key: 'k' }));
    expect(notifRow({ id: 'a', from: 'p1', key: 'k' })).not.toBe(notifRow({ id: 'a', from: 'p2', key: 'k' }));
    expect(notifRow({ id: 'a' })).not.toBe(notifRow({ id: 'b' }));
    expect(notifRow(null)).toBe('id\u0000');
  });
});
