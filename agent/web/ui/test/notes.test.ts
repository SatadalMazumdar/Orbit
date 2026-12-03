// SPDX-License-Identifier: GPL-3.0-or-later
import { describe, expect, it } from 'vitest';
import { buildTree, cellText, chipHue, cleanName, countItems, fileIcon, flattenTree, fmtDate, fmtSize, freeName, highlight, isOverdue, noteFile, parseCell, searchTerms, shownProps, sortRows, syncStatus, treeKey, uploadFolder, type Entry, type Row } from '../src/lib/notes.svelte';

describe('buildTree', () => {
  it('nests, makes up missing folders, hides database schemas, folders first', () => {
    const e: Entry[] = [
      { path: 'b.md', kind: 'note', title: 'B' }, { path: 'A/x.png', kind: 'file' }, { path: 'A', kind: 'folder' },
      { path: 'Deep/er/n.md', kind: 'note' }, { path: 'DB/_database.json', kind: 'file' }, { path: 'DB/row.md', kind: 'note' },
    ];
    const t = buildTree(e);
    expect(t.map((n) => n.name)).toEqual(['A', 'DB', 'Deep', 'b.md']);
    expect(t[1].children.map((n) => n.name)).toEqual(['row.md']);
    expect(t[2].children[0].entry).toEqual({ path: 'Deep/er', kind: 'folder' });
    expect(t[2].children[0].children[0].entry.path).toBe('Deep/er/n.md');
  });
  it('sorts names naturally', () => {
    const t = buildTree([{ path: 'n10.md', kind: 'note' }, { path: 'n2.md', kind: 'note' }]);
    expect(t.map((n) => n.name)).toEqual(['n2.md', 'n10.md']);
  });
});

describe('names', () => {
  it('cleans what people type', () => {
    expect(cleanName(' a/b:c?  d. ')).toBe('a b c d');
    expect(cleanName('..hidden')).toBe('hidden');
    expect(noteFile('Plan: Q4')).toBe('Plan Q4.md');
    expect(noteFile('x.md')).toBe('x.md');
    expect(noteFile('   ')).toBe('Untitled.md');
  });
  it('finds a free name', () => {
    expect(freeName('F', 'a.png', ['F/a.png', 'f/A 2.png'])).toBe('F/a 3.png');
    expect(freeName('', 'n.md', [])).toBe('n.md');
  });
  it('formats sizes', () => {
    expect(fmtSize(512)).toBe('512 B');
    expect(fmtSize(1536)).toBe('1.5 KB');
    expect(fmtSize(30 * 1024 * 1024)).toBe('30 MB');
  });
});

describe('database cells', () => {
  it('parses by field type', () => {
    expect(parseCell('number', ' 4.5 ')).toBe(4.5);
    expect(parseCell('number', '')).toBeNull();
    expect(parseCell('multi', 'a, b,,c')).toEqual(['a', 'b', 'c']);
    expect(parseCell('checkbox', 'yes')).toBe(true);
    expect(parseCell('checkbox', false)).toBe(false);
    expect(parseCell('date', '2026-11-14')).toBe('2026-11-14');
  });
  it('shows values as text', () => {
    expect(cellText(['a', 2])).toBe('a, 2');
    expect(cellText(true)).toBe('✓');
    expect(cellText(null)).toBe('');
  });
  it('sorts with empties last both ways', () => {
    const r = (title: string, p?: number): Row => ({ path: `${title}.md`, title, props: p === undefined ? {} : { p }, mtime: 0, hash: '' });
    const rows = [r('a', 10), r('b'), r('c', 2), r('d', 33)];
    expect(sortRows(rows, 'p', false).map((x) => x.title)).toEqual(['c', 'a', 'd', 'b']);
    expect(sortRows(rows, 'p', true).map((x) => x.title)).toEqual(['d', 'a', 'c', 'b']);
    expect(sortRows(rows, 'title', true).map((x) => x.title)).toEqual(['d', 'c', 'b', 'a']);
  });
  it('shownProps skips title and tags, keeps file order', () => {
    expect(shownProps({ props: { tags: ['x'], due: '1', title: 't', a: 1 }, propOrder: ['title', 'due', 'tags', 'a'] })).toEqual([['due', '1'], ['a', 1]]);
  });
});

describe('sidebar tree', () => {
  const t = buildTree([{ path: 'A/x.md', kind: 'note' }, { path: 'A/B/y.md', kind: 'note' }, { path: 'A/B/z.png', kind: 'file' }, { path: 'E', kind: 'folder' }, { path: 'n.md', kind: 'note' }]);
  it('shows the children of open folders only, with depth', () => {
    expect(flattenTree(t, {}).map((r) => r.node.entry.path)).toEqual(['A', 'E', 'n.md']);
    expect(flattenTree(t, { A: true, 'A/B': true }).map((r) => `${r.depth}:${r.node.entry.path}`)).toEqual(['0:A', '1:A/B', '2:A/B/y.md', '2:A/B/z.png', '1:A/x.md', '0:E', '0:n.md']);
    expect(flattenTree(t, { 'A/B': true }).length).toBe(3); // open, but inside a closed folder
  });
  it('counts what is inside a folder at any depth', () => {
    expect(countItems(t[0])).toBe(3);
    expect(countItems(t[1])).toBe(0);
  });
  it('keys: down/up/home/end move, right opens then enters, left closes then goes to the parent', () => {
    const open = { A: true };
    const rows = flattenTree(t, open); // A, A/B, A/x.md, E, n.md
    expect(treeKey(rows, 0, 'ArrowDown', open)).toEqual({ focus: 1 });
    expect(treeKey(rows, 4, 'ArrowDown', open)).toEqual({ focus: 4 });
    expect(treeKey(rows, 0, 'ArrowUp', open)).toEqual({ focus: 0 });
    expect(treeKey(rows, 2, 'End', open)).toEqual({ focus: 4 });
    expect(treeKey(rows, 2, 'Home', open)).toEqual({ focus: 0 });
    expect(treeKey(rows, 1, 'ArrowRight', open)).toEqual({ toggle: { path: 'A/B', on: true } });
    expect(treeKey(rows, 0, 'ArrowRight', open)).toEqual({ focus: 1 });
    expect(treeKey(rows, 0, 'ArrowLeft', open)).toEqual({ toggle: { path: 'A', on: false } });
    expect(treeKey(rows, 2, 'ArrowLeft', open)).toEqual({ focus: 0 });
    expect(treeKey(rows, 4, 'ArrowLeft', open)).toEqual({});
    expect(treeKey(rows, 4, 'ArrowRight', open)).toEqual({});
    expect(treeKey(rows, 0, 'a', open)).toBeNull();
    expect(treeKey(rows, 9, 'ArrowDown', open)).toBeNull();
  });
  it('picks icons by kind', () => {
    expect([fileIcon({ kind: 'folder', path: 'a' }), fileIcon({ kind: 'note', path: 'a.md' }), fileIcon({ kind: 'file', path: 'a.PNG' }), fileIcon({ kind: 'file', path: 'a.zip' }), fileIcon({ kind: 'file', path: 'a.pdf' })])
      .toEqual(['folder', 'note', 'image', 'archive', 'file']);
  });
});

describe('search highlights', () => {
  it('takes the words worth marking from a query', () => {
    expect(searchTerms('orbit "release notes" -draft #todo tag:x in:Projects path:a')).toEqual(['orbit', 'release notes']);
    expect(searchTerms('-"not this" yes')).toEqual(['yes']);
    expect(searchTerms('  ')).toEqual([]);
  });
  it('marks matches at the start of words, any case, longest first', () => {
    expect(highlight('Orbit notes: reorbit the orbital', 'orb')).toEqual([{ t: 'Orb', hit: true }, { t: 'it notes: reorbit the ', hit: false }, { t: 'orb', hit: true }, { t: 'ital', hit: false }]);
    expect(highlight('note notes', 'note notes').filter((s) => s.hit).map((s) => s.t)).toEqual(['note', 'notes']);
    expect(highlight('plain', '#tag')).toEqual([{ t: 'plain', hit: false }]);
    expect(highlight('', 'x')).toEqual([]);
  });
  it('treats the query as text, never as a pattern or markup', () => {
    expect(highlight('a (b) [c] <b>x</b>', '(b) [c] <b>x').filter((s) => s.hit).map((s) => s.t)).toEqual(['(b)', '[c]', '<b>x']);
    expect(() => highlight('x', '[ ( * + ? \\ ^ $ { |')).not.toThrow();
    expect(highlight('héllo wörld', 'wör').find((s) => s.hit)?.t).toBe('wör');
  });
});

describe('sync status pill', () => {
  const now = Date.parse('2026-11-14T12:00:00Z');
  const ago = (s: number) => new Date(now - s * 1000).toISOString();
  it('says who it is in sync with, and since when', () => {
    expect(syncStatus({ sync: { on: true, peers: [{ id: 'a', name: 'Laptop', lastSync: ago(20) }, { id: 'b', name: 'Mac', lastSync: ago(400) }] } }, now)).toMatchObject({ tone: 'ok', text: 'Synced with 2 PCs · just now' });
    expect(syncStatus({ sync: { on: true, peers: [{ id: 'a', name: 'Laptop', lastSync: now - 300000 }] } }, now)?.text).toBe('Synced with 1 PC · 5 min ago');
  });
  it('off, alone, waiting, busy', () => {
    expect(syncStatus({ sync: { on: false, peers: [] } }, now)).toMatchObject({ tone: 'off', text: 'Sync is off' });
    expect(syncStatus({ sync: { on: true, peers: [] } }, now)).toMatchObject({ tone: 'off', text: 'Only on this PC' });
    expect(syncStatus({ sync: { on: true, peers: [{ id: 'a', name: 'Laptop' }] } }, now)).toMatchObject({ tone: 'busy', text: 'Waiting for 1 PC…' });
    expect(syncStatus({ sync: { on: true, peers: [{ id: 'a', name: 'Laptop', lastSync: ago(5), pending: 3 }] } }, now)).toMatchObject({ tone: 'busy', text: 'Syncing 3 files…' });
    expect(syncStatus(null)).toBeNull();
  });
  it('errors: one of several is a warning, all of them an error, with the reason in the detail', () => {
    const some = syncStatus({ sync: { on: true, peers: [{ id: 'a', name: 'Laptop', lastSync: ago(30) }, { id: 'b', name: 'Mac', lastError: 'offline' }] } }, now)!;
    expect(some).toMatchObject({ tone: 'warn', text: 'Synced with 1 of 2 PCs · just now' });
    expect(some.detail).toContain('Mac: offline');
    expect(syncStatus({ sync: { on: true, peers: [{ id: 'b', name: 'Mac', lastError: 'offline' }] } }, now)).toMatchObject({ tone: 'err', text: 'Can’t sync with Mac' });
    expect(syncStatus({ sync: { on: true, peers: [{ id: 'a', name: 'A', lastError: 'x' }, { id: 'b', name: 'B', lastError: 'y' }] } }, now)?.text).toBe('Can’t sync with 2 PCs');
  });
});

describe('database chips and dates', () => {
  it('colors options by their place, keeps the usual meanings, and is stable for unknown ones', () => {
    const opts = ['todo', 'doing', 'done'];
    expect(chipHue('done', opts)).toBe(150);
    expect(chipHue('Todo', opts)).toBe(-1);
    expect(chipHue('doing', opts)).toBe(chipHue('DOING ', opts));
    expect(chipHue('orbit')).toBe(chipHue('orbit'));
    expect(chipHue('orbit')).toBeGreaterThanOrEqual(0);
  });
  it('formats dates for people and leaves other text alone', () => {
    const now = new Date(2026, 10, 14);
    expect(fmtDate('2026-11-20', now)).toBe('Nov 20');
    expect(fmtDate('2025-01-05', now)).toBe('Jan 5, 2025');
    expect(fmtDate('2026-11-14T09:30', now)).toBe('Nov 14, 09:30');
    expect(fmtDate('someday', now)).toBe('someday');
    expect(fmtDate(null, now)).toBe('');
    expect(isOverdue('2026-11-13', now)).toBe(true);
    expect(isOverdue('2026-11-14', now)).toBe(false);
    expect(isOverdue('x', now)).toBe(false);
  });
  it('the vault root as an upload folder is "/" ("" would mean Files)', () => {
    expect(uploadFolder('')).toBe('/');
    expect(uploadFolder('Trip')).toBe('Trip');
  });
});
