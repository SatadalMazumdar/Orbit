// SPDX-License-Identifier: GPL-3.0-or-later
import { afterEach, describe, expect, it, vi } from 'vitest';
import { CHUNK, MAX_FILE, backoff, nextRange, pct, plan, uploadResumable } from '../src/lib/transfers.svelte';

const file = (name: string, size = 1) => ({ name, size }) as unknown as File;

describe('what a pick or drop becomes', () => {
  it('one folder send when everything shares a top folder', () => {
    const p = plan([{ file: file('a.jpg'), path: 'Trip/a.jpg' }, { file: file('b.jpg'), path: 'Trip/day 2/b.jpg' }]);
    expect(p.folder).toBe('Trip');
    expect(p.items.map((i) => i.rel)).toEqual(['a.jpg', 'day 2/b.jpg']);
  });
  it('a backslash in a name becomes _', () => {
    expect(plan([{ file: file('a\\b.jpg'), path: 'Trip/a\\b.jpg' }]).items[0].rel).toBe('a_b.jpg');
  });
  it('loose files otherwise, and files over 8 GB are refused up front', () => {
    const p = plan([{ file: file('a.txt'), path: 'a.txt' }, { file: file('huge.iso', MAX_FILE + 1), path: 'huge.iso' }]);
    expect(p.folder).toBe('');
    expect(p.items.map((i) => i.file.name)).toEqual(['a.txt']);
    expect(p.refused[0]).toContain('8 GB');
  });
  it('a folder past 10,000 files is refused whole', () => {
    const many = Array.from({ length: 10001 }, (_, i) => ({ file: file(`${i}`), path: `Big/${i}` }));
    const p = plan(many);
    expect(p.items).toEqual([]);
    expect(p.refused[0]).toContain('zip it');
  });
});

describe('parts and retries', () => {
  it('cuts a file into parts and backs off', () => {
    expect(nextRange(0, 10, 4)).toEqual({ start: 0, end: 4 });
    expect(nextRange(8, 10, 4)).toEqual({ start: 8, end: 10 });
    expect(nextRange(0, 3 * CHUNK)).toEqual({ start: 0, end: CHUNK });
    expect([1, 2, 3, 10].map(backoff)).toEqual([1000, 2000, 4000, 15000]);
    expect(pct(5, 10)).toBe(50);
    expect(pct(5, 0)).toBe(0);
  });
});

// A fake agent: PUTs append at the right offset; the first PUT drops half way (what arrived is kept).
function fakeAgent(size: number) {
  const st = { offset: 0, puts: [] as number[], dropped: false, done: false };
  const json = (status: number, body: unknown) => ({ ok: status < 300, status, json: async () => body });
  vi.stubGlobal('fetch', async (path: string, init: { method?: string; body?: string }) => {
    if (path === '/api/uploads' && init.method === 'POST') return json(200, { uploadId: '0123456789abcdef', offset: 0, size });
    if (path === '/api/uploads/0123456789abcdef' && init.method === 'GET') return json(200, { offset: st.offset, size });
    if (path === '/api/uploads/0123456789abcdef/done') { st.done = true; return json(200, { fileId: 'aaaaaaaaaaaaaaaa', name: 'f.bin', size }); }
    return json(404, { error: 'no' });
  });
  class XHR {
    status = 0; responseText = ''; url = '';
    upload = { onprogress: (_: { loaded: number }) => {} };
    onload = () => {}; onerror = () => {}; onabort = () => {};
    open(_m: string, url: string) { this.url = url; }
    setRequestHeader() {}
    abort() { this.onabort(); }
    send(body: Blob) {
      const off = Number(new URL(this.url, 'http://x').searchParams.get('offset'));
      st.puts.push(off);
      queueMicrotask(() => {
        if (off !== st.offset) { this.status = 409; this.responseText = JSON.stringify({ offset: st.offset }); return this.onload(); }
        if (!st.dropped) { st.dropped = true; st.offset += Math.floor(body.size / 2); return this.onerror(); }
        st.offset += body.size;
        this.upload.onprogress({ loaded: body.size });
        this.status = 200; this.responseText = JSON.stringify({ offset: st.offset, size }); this.onload();
      });
    }
  }
  vi.stubGlobal('XMLHttpRequest', XHR);
  return st;
}

describe('resumable upload', () => {
  afterEach(() => { vi.unstubAllGlobals(); vi.useRealTimers(); });
  it('goes on from the offset the PC has after a drop', async () => {
    vi.useFakeTimers();
    const size = 1000;
    const st = fakeAgent(size);
    const f = { name: 'f.bin', size, slice: (a: number, b: number) => new Blob([new Uint8Array(b - a)]) } as unknown as File;
    const seen: number[] = [];
    const p = uploadResumable(f, new AbortController().signal, (d) => seen.push(d));
    let out: unknown;
    p.then((v) => (out = v));
    for (let i = 0; i < 20 && out === undefined; i++) await vi.advanceTimersByTimeAsync(2000);
    expect(out).toEqual({ fileId: 'aaaaaaaaaaaaaaaa', name: 'f.bin', size });
    expect(st.puts).toEqual([0, 500]); // dropped at 500: asked where it stood, went on from there
    expect(st.done).toBe(true);
    expect(seen.at(-1)).toBe(size);
  });
});
