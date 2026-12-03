// SPDX-License-Identifier: GPL-3.0-or-later
import { describe, expect, it } from 'vitest';
import { cleanRel, fraction, fromFileList, newJob, planImport, sentBytes, skipReason, step, summary, topFolder, walkEntries, type FsEntry, type ImportItem, type Job } from '../src/lib/vaultImport.svelte';

const file = (name: string, size = 1, rel = '') => ({ name, size, webkitRelativePath: rel }) as unknown as File;
const fsFile = (name: string, size = 1): FsEntry => ({ isFile: true, isDirectory: false, name, file: (ok) => ok(file(name, size)) });
// a directory whose reader hands its entries out in batches of two, like Chromium does (in batches of 100)
const fsDir = (name: string, kids: FsEntry[]): FsEntry => ({
  isFile: false, isDirectory: true, name,
  createReader: () => { let i = 0; return { readEntries: (ok) => { const b = kids.slice(i, i + 2); i += 2; ok(b); } }; },
});

describe('walking dropped folders', () => {
  it('lists every file with its path from the drop, across reader batches', async () => {
    const items = await walkEntries([
      fsDir('Trip', [fsFile('day 1.md'), fsFile('day 2.md'), fsFile('day 3.md'), fsDir('photos', [fsFile('a.png'), fsDir('raw', [fsFile('b.dng')])]), fsDir('empty', [])]),
      fsFile('loose.txt'), null,
    ]);
    expect(items.map((i) => i.path)).toEqual(['Trip/day 1.md', 'Trip/day 2.md', 'Trip/day 3.md', 'Trip/photos/a.png', 'Trip/photos/raw/b.dng', 'loose.txt']);
  });
  it('does not descend into hidden folders, and survives unreadable entries', async () => {
    const bad: FsEntry = { isFile: true, isDirectory: false, name: 'locked.md', file: (_ok, err) => err?.(new Error('denied')) };
    const noRead: FsEntry = { isFile: false, isDirectory: true, name: 'Broken', createReader: () => ({ readEntries: (_ok, err) => err?.(new Error('x')) }) };
    const items = await walkEntries([fsDir('V', [fsDir('.obsidian', [fsFile('app.json')]), fsDir('.git', [fsFile('HEAD')]), bad, fsFile('n.md')]), noRead]);
    expect(items.map((i) => i.path)).toEqual(['V/n.md']);
  });
  it('stops at the limit', async () => {
    const items = await walkEntries([fsDir('Big', Array.from({ length: 50 }, (_, i) => fsFile(`${i}.md`)))], 10);
    expect(items.length).toBe(10);
  });
  it('picked folders keep webkitRelativePath; plain files their name', () => {
    expect(fromFileList([file('a.md', 1, 'Vault/sub/a.md'), file('b.png')]).map((i) => i.path)).toEqual(['Vault/sub/a.md', 'b.png']);
    expect(fromFileList(null)).toEqual([]);
  });
});

describe('what gets imported', () => {
  it('cleans relative paths: no .., no empty parts, forward slashes', () => {
    expect(cleanRel('..\\..\\Trip//day 1.md')).toBe('Trip/day 1.md');
    expect(cleanRel('/a/./b/ ')).toBe('a/b');
    expect(cleanRel('../../etc/passwd')).toBe('etc/passwd');
  });
  it('skips hidden names, system files and files that are too big', () => {
    expect(skipReason('a/b.md')).toBe('');
    expect(skipReason('.obsidian/app.json')).toBe('hidden');
    expect(skipReason('a/.hidden.md')).toBe('hidden');
    expect(skipReason('a/Thumbs.db')).toBe('system file');
    expect(skipReason('a/.DS_Store')).toBe('system file');
    expect(skipReason('big.iso', 600 * 1024 * 1024)).toBe('bigger than 512 MB');
  });
  it('plans: sorted, de-duplicated, with the skipped ones and why (system files silently)', () => {
    const list: ImportItem[] = [
      { file: file('b.md'), path: 'V/b.md' }, { file: file('a.md'), path: 'V\\a.md' }, { file: file('a.md'), path: 'v/A.md' },
      { file: file('x'), path: 'V/.git/x' }, { file: file('Thumbs.db'), path: 'V/Thumbs.db' }, { file: file('n10.md'), path: 'V/n10.md' }, { file: file('n2.md'), path: 'V/n2.md' },
    ];
    const p = planImport(list);
    expect(p.items.map((i) => i.path)).toEqual(['V/a.md', 'V/b.md', 'V/n2.md', 'V/n10.md']);
    expect(p.skipped).toEqual([{ path: 'V/.git/x', reason: 'hidden' }]);
  });
  it('finds the one top folder', () => {
    expect(topFolder([{ path: 'Trip/a.md' }, { path: 'Trip/x/b.md' }])).toBe('Trip');
    expect(topFolder([{ path: 'Trip/a.md' }, { path: 'Other/b.md' }])).toBe('');
    expect(topFolder([{ path: 'Trip/a.md' }, { path: 'loose.md' }])).toBe('');
    expect(topFolder([])).toBe('');
  });
});

describe('import progress', () => {
  const run = (j: Job, ...evs: Parameters<typeof step>[1][]) => evs.reduce(step, j);
  it('counts files and bytes, with several on their way at once', () => {
    let j = newJob('files', 'Trip', 'Trip', 3, 300);
    j = run(j, { t: 'start', path: 'a' }, { t: 'start', path: 'b' }, { t: 'progress', path: 'a', loaded: 50 }, { t: 'progress', path: 'b', loaded: 20 });
    expect(sentBytes(j)).toBe(70);
    expect(fraction(j)).toBeCloseTo(70 / 300);
    expect(j.current).toBe('b');
    j = run(j, { t: 'progress', path: 'a', loaded: 30 }); // a late, smaller tick never moves it back
    expect(sentBytes(j)).toBe(70);
    j = run(j, { t: 'ok', path: 'a', size: 100 }, { t: 'fail', path: 'b', size: 100, reason: 'name taken' });
    expect([j.done, j.imported, j.failed.length, sentBytes(j)]).toEqual([2, 1, 1, 200]);
    j = run(j, { t: 'start', path: 'c' }, { t: 'ok', path: 'c', size: 100 }, { t: 'finish' });
    expect(j.phase).toBe('done');
    expect(fraction(j)).toBe(1);
    expect(summary(j)).toBe('2 files imported · 1 failed');
  });
  it('never reports more than the total (multipart overhead)', () => {
    const j = run(newJob('files', 'x', '', 1, 10), { t: 'start', path: 'a' }, { t: 'progress', path: 'a', loaded: 400 });
    expect(sentBytes(j)).toBe(10);
    expect(fraction(j)).toBe(1);
  });
  it('cancel ends it; later events change nothing', () => {
    let j = run(newJob('files', 'x', '', 5, 500), { t: 'start', path: 'a' }, { t: 'ok', path: 'a', size: 100 }, { t: 'start', path: 'b' }, { t: 'cancel' });
    expect(j.phase).toBe('cancelled');
    expect(j.active).toEqual({});
    const after = run(j, { t: 'ok', path: 'b', size: 100 }, { t: 'progress', path: 'b', loaded: 5 }, { t: 'finish' });
    expect(after).toBe(j);
    expect(summary(j)).toBe('1 file imported · cancelled with 4 to go');
  });
  it('a zip: upload, unpacking, then the agent’s result', () => {
    let j = run(newJob('zip', 'Export.zip', '', 1, 1000), { t: 'start', path: 'Export.zip' }, { t: 'progress', path: 'Export.zip', loaded: 1000 }, { t: 'unpacking' });
    expect(j.phase).toBe('unpacking');
    j = run(j, { t: 'zipped', folder: 'Imported/2026-11-14 0930', imported: 42, skipped: [{ path: 'x.exe', reason: 'not allowed' }] });
    expect([j.phase, j.folder, j.imported]).toEqual(['done', 'Imported/2026-11-14 0930', 42]);
    expect(summary(j)).toBe('42 files imported · 1 skipped');
  });
  it('a failed zip says why; empty jobs do not divide by zero', () => {
    const j = run(newJob('zip', 'x.zip', '', 1, 10), { t: 'error', reason: 'not a zip file' });
    expect([j.phase, summary(j)]).toEqual(['failed', 'not a zip file']);
    expect(fraction(newJob('files', 'x', '', 0, 0))).toBe(0);
    expect(fraction(run(newJob('files', 'x', '', 2, 0), { t: 'start', path: 'a' }, { t: 'ok', path: 'a', size: 0 }))).toBe(0.5);
  });
});
