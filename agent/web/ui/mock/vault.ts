// SPDX-License-Identifier: GPL-3.0-or-later
// Mock of Orbit Notes (docs/NOTES.md 3) for `npm run dev`: an in-memory vault with a few notes, a Tasks database
// and a shared file. Front matter handling is just enough for the demo (scalars and inline lists). Never built.
import type { IncomingMessage, ServerResponse } from 'node:http';
import { crc32, deflateSync, inflateRawSync } from 'node:zlib';

type Item = { content?: string; bytes?: Buffer; mtime: number };
const now = Date.now();
// png: a small RGB picture drawn by fn (the demo's screenshots and photos), so thumbnails show something.
function png(w: number, h: number, fn: (x: number, y: number) => [number, number, number]): Buffer {
  const rawPx = Buffer.alloc((w * 3 + 1) * h);
  for (let y = 0; y < h; y++) for (let x = 0; x < w; x++) rawPx.set(fn(x / w, y / h), y * (w * 3 + 1) + 1 + x * 3);
  const chunk = (type: string, data: Buffer) => { const b = Buffer.alloc(12 + data.length); b.writeUInt32BE(data.length, 0); b.write(type, 4, 'latin1'); data.copy(b, 8); b.writeUInt32BE(crc32(b.subarray(4, 8 + data.length)) >>> 0, 8 + data.length); return b; };
  const head = Buffer.alloc(13); head.writeUInt32BE(w, 0); head.writeUInt32BE(h, 4); head.set([8, 2, 0, 0, 0], 8);
  return Buffer.concat([Buffer.from([137, 80, 78, 71, 13, 10, 26, 10]), chunk('IHDR', head), chunk('IDAT', deflateSync(rawPx)), chunk('IEND', Buffer.alloc(0))]);
}
const mix = (a: number[], b: number[], t: number): [number, number, number] => [0, 1, 2].map((i) => Math.round(a[i] + (b[i] - a[i]) * t)) as [number, number, number];
const PNG = png(320, 200, (x, y) => (y > 0.16 && y < 0.2 && x > 0.08 && x < 0.5 ? [250, 250, 250] : y > 0.32 && y < 0.8 && x > 0.08 && x < 0.92 ? mix([28, 28, 32], [35, 35, 40], x) : mix([9, 9, 11], [16, 40, 32], (x + y) / 2)));
const BEACH = png(320, 240, (x, y) => (y < 0.55 ? mix([56, 132, 220], [190, 225, 250], y / 0.55) : y < 0.7 ? mix([20, 150, 170], [60, 190, 190], x) : mix([238, 214, 160], [214, 180, 120], y)));
const MAP = png(320, 240, (x, y) => ((Math.abs(x - y) < 0.02 || Math.abs(x + y - 1.1) < 0.015) ? [250, 250, 250] : (Math.floor(x * 6) + Math.floor(y * 5)) % 2 ? [205, 228, 200] : [226, 236, 215]));

function seed(): Map<string, Item> {
  const m = new Map<string, Item>();
  const put = (p: string, content: string, ago: number) => m.set(p, { content, mtime: now - ago * 60000 });
  put('Welcome.md', `# Welcome to Orbit Notes\n\nYour notes live in a plain folder on this PC and stay in sync with your other PCs. Open the same folder in **Obsidian** and it just works.\n\n- [[Ideas]] — a scratchpad\n- [[Projects/Orbit launch|Orbit launch]] — a project page\n- Files you drop in **Shared files** reach every PC\n\n> [!tip] For AI agents\n> Claude Code and other agents can search, read and write these notes with Orbit's MCP tools.\n\n#orbit #start\n`, 300);
  put('Ideas.md', `---\ntags: [ideas]\n---\n# Ideas\n\n- [ ] Notes widget on the island\n- [x] Sync the vault between PCs\n- [ ] ==Daily review== routine for agents\n\nSee also [[Welcome]] and [[Not written yet]].\n`, 40);
  put('Projects/Orbit launch.md', `---\nstatus: doing\nowner: Alex\ndue: 2026-11-30\n---\n# Orbit launch\n\n| Step | Owner | Done |\n|---|---|:-:|\n| Landing page | Alex | ✓ |\n| Release notes | Claude | |\n\n\`\`\`bash\n./build.sh --release\n\`\`\`\n\n![[Files/screenshot.png]]\n`, 15);
  put('Inbox/2026-11-14.md', `- 09:12 call the bank about the card #todo\n- 11:40 Claude: build passed on teams-concept\n`, 5);
  put('Databases/Tasks/_database.json', JSON.stringify({ name: 'Tasks', description: 'Things to do, by status and due date', fields: [
    { name: 'status', type: 'select', options: ['todo', 'doing', 'done'] }, { name: 'due', type: 'date' }, { name: 'priority', type: 'number' },
    { name: 'labels', type: 'multi', options: ['orbit', 'notes', 'home'] }, { name: 'urgent', type: 'checkbox' }, { name: 'link', type: 'url' }] }, null, 2), 600);
  put('Databases/Tasks/Ship Notes.md', `---\nstatus: doing\ndue: 2026-11-20\npriority: 1\nlabels: [orbit, notes]\nurgent: true\nlink: https://github.com/orbit/notes\n---\nThe vault, sync and MCP tools.\n`, 20);
  put('Databases/Tasks/Write release notes.md', `---\nstatus: todo\ndue: 2026-11-25\npriority: 2\nlabels: [orbit]\n---\n`, 60);
  put('Databases/Tasks/Renew domain.md', `---\nstatus: done\npriority: 3\n---\n`, 2000);
  m.set('Files/screenshot.png', { bytes: PNG, mtime: now - 90 * 60000 });
  m.set('Files/Trip/beach.png', { bytes: BEACH, mtime: now - 200 * 60000 });
  m.set('Files/Trip/map.png', { bytes: MAP, mtime: now - 210 * 60000 });
  m.set('Files/backup.zip', { bytes: Buffer.from('PK'), mtime: now - 5 * 86400000 });
  put('Projects/Reading.md', `---\ntags: [reading]\n---\n# Reading view\n\nA paragraph with **bold**, *italic*, ~~struck~~, ==highlight==, \`inline code\` and a [link](https://example.com). Long lines wrap at a comfortable measure so the eye finds the next line without effort.\n\n## Lists\n\n1. First\n2. Second\n   - nested bullet\n   - another\n3. Third\n\n- [ ] An open task\n- [x] A finished task\n\n## Callouts\n\n> [!note]\n> Plain note.\n\n> [!warning] Careful\n> This one warns.\n\n> [!danger] Stop\n> This one is red.\n\n> An ordinary quote, set apart from the text.\n\n### Code\n\n\`\`\`ts\nexport const answer = (n: number) => n * 42;\n\`\`\`\n\n---\n\n| Field | Type | Notes |\n|---|---|--:|\n| status | select | 3 |\n| due | date | 12 |\n`, 25);
  m.set('Files/Invoice 2026-10.pdf', { bytes: Buffer.from('%PDF-1.4 mock'), mtime: now - 3 * 86400000 });
  return m;
}

const cleanRel = (p: string) => p.replace(/\\/g, '/').split('/').map((x) => x.trim()).filter((x) => x && x !== '.' && x !== '..').join('/');

// unzip: the entries of a .zip from its central directory (stored and deflated entries; anything else: data null).
function unzip(buf: Buffer): { name: string; data: Buffer | null }[] {
  let e = buf.length - 22;
  while (e >= 0 && buf.readUInt32LE(e) !== 0x06054b50) e--;
  if (e < 0) throw new Error('not a zip');
  const n = buf.readUInt16LE(e + 10);
  let o = buf.readUInt32LE(e + 16);
  const out: { name: string; data: Buffer | null }[] = [];
  for (let i = 0; i < n && buf.readUInt32LE(o) === 0x02014b50; i++) {
    const method = buf.readUInt16LE(o + 10), csize = buf.readUInt32LE(o + 20), nl = buf.readUInt16LE(o + 28), xl = buf.readUInt16LE(o + 30), cl = buf.readUInt16LE(o + 32), lo = buf.readUInt32LE(o + 42);
    const name = buf.subarray(o + 46, o + 46 + nl).toString('utf8');
    const start = lo + 30 + buf.readUInt16LE(lo + 26) + buf.readUInt16LE(lo + 28), body = buf.subarray(start, start + csize);
    let data: Buffer | null = null;
    try { data = method === 0 ? Buffer.from(body) : method === 8 ? inflateRawSync(body) : null; } catch { data = null; }
    out.push({ name, data });
    o += 46 + nl + xl + cl;
  }
  return out;
}

const parent = (p: string) => (p.includes('/') ? p.slice(0, p.lastIndexOf('/')) : '');
const base = (p: string) => p.slice(p.lastIndexOf('/') + 1);

function fm(content: string): { props: Record<string, unknown>; order: string[]; body: string } {
  const m = /^---\n([\s\S]*?)\n---\n?/.exec(content);
  if (!m) return { props: {}, order: [], body: content };
  const props: Record<string, unknown> = {}, order: string[] = [];
  for (const l of m[1].split('\n')) {
    const i = l.indexOf(':');
    if (i < 1) continue;
    const k = l.slice(0, i).trim(), v = l.slice(i + 1).trim();
    order.push(k);
    props[k] = v.startsWith('[') ? v.slice(1, -1).split(',').map((x) => x.trim()).filter(Boolean)
      : v === 'true' || v === 'false' ? v === 'true' : v !== '' && !isNaN(Number(v)) ? Number(v) : v || null;
  }
  return { props, order, body: content.slice(m[0].length) };
}
function render(props: Record<string, unknown>, order: string[], body: string): string {
  const keys = [...order.filter((k) => k in props), ...Object.keys(props).filter((k) => !order.includes(k))];
  if (!keys.length) return body;
  return `---\n${keys.map((k) => { const v = props[k]; return `${k}: ${Array.isArray(v) ? `[${v.join(', ')}]` : v ?? ''}`; }).join('\n')}\n---\n${body}`;
}
const titleOf = (p: string, c: string) => (fm(c).props.title as string) || /^#\s+(.+)$/m.exec(fm(c).body)?.[1]?.trim() || base(p).replace(/\.md$/, '');
const tagsOf = (c: string) => {
  const { props, body } = fm(c);
  const t = new Set<string>(Array.isArray(props.tags) ? (props.tags as string[]) : []);
  for (const m of body.matchAll(/(?:^|\s)#([\p{L}\p{N}_/-]+)/gu)) if (!/^\d+$/.test(m[1])) t.add(m[1]);
  return [...t];
};
const linksOf = (c: string) => [...new Set([...fm(c).body.matchAll(/!?\[\[([^\]|#]+)/g)].map((m) => m[1].trim()))];

export function vaultMock(publish: (type: string, data?: unknown) => void) {
  const v = seed();
  let sync = true, dir = '';
  const hash = (p: string) => `${p.length}-${v.get(p)?.mtime}`;
  const changed = () => publish('vault', {});
  const find = (p: string) => [...v.keys()].find((k) => k.toLowerCase() === p.toLowerCase());
  const resolve = (t: string) => find(t) || find(`${t}.md`) || [...v.keys()].find((k) => base(k).toLowerCase() === `${t}.md`.toLowerCase() || base(k).toLowerCase() === t.toLowerCase()) || '';
  const folders = () => { const s = new Set<string>(['Inbox', 'Files']); for (const k of v.keys()) for (let d = parent(k); d; d = parent(d)) s.add(d); return s; };
  const note = (p: string) => {
    const it = v.get(p)!, c = it.content!, f = fm(c);
    const backlinks = [...v.entries()].filter(([k, x]) => k !== p && x.content && linksOf(x.content).some((l) => resolve(l) === p)).map(([k, x]) => ({ path: k, title: titleOf(k, x.content!) }));
    return { path: p, title: titleOf(p, c), content: c, props: f.props, propOrder: f.order, tags: tagsOf(c), links: linksOf(c).map((t) => ({ target: t, path: resolve(t) || undefined })),
      backlinks, hash: hash(p), size: c.length, mtime: it.mtime };
  };
  const entry = (p: string) => { const it = v.get(p)!; return it.content !== undefined && p.endsWith('.md') ? { path: p, kind: 'note', size: it.content.length, mtime: it.mtime, title: titleOf(p, it.content), tags: tagsOf(it.content) } : { path: p, kind: 'file', size: it.bytes?.length ?? it.content?.length ?? 0, mtime: it.mtime }; };
  const hit = (p: string, q = '') => { const e = entry(p) as any; const body = v.get(p)!.content && e.kind === 'note' ? fm(v.get(p)!.content!).body.replace(/```[\s\S]*?```/g, ' ').replace(/^#\s.*$/m, ' ').replace(/!?\[\[([^\]|]*\|)?([^\]]*)\]\]/g, '$2').replace(/[#>*_`~=|]+|^\s*[-:]+\s*$/gm, ' ').replace(/\s+/g, ' ').trim() : ''; const i = q ? body.toLowerCase().indexOf(q.toLowerCase()) : 0; return { path: p, kind: e.kind, title: e.title || base(p), score: 1, snippet: body.slice(Math.max(0, i - 40), Math.max(0, i - 40) + 160), tags: e.tags, mtime: e.mtime }; };
  const dbs = () => [...v.keys()].filter((k) => base(k) === '_database.json').map((k) => {
    const s = JSON.parse(v.get(k)!.content!), d = parent(k);
    return { path: d, ...s, rows: [...v.keys()].filter((x) => parent(x) === d && x.endsWith('.md') && !base(x).startsWith('_')).length };
  });
  const rows = (d: string) => [...v.keys()].filter((x) => parent(x) === d && x.endsWith('.md') && !base(x).startsWith('_')).map((p) => ({ path: p, title: titleOf(p, v.get(p)!.content!), props: fm(v.get(p)!.content!).props, mtime: v.get(p)!.mtime, hash: hash(p) }));
  const write = (p: string, content: string) => { v.set(p, { content, mtime: Date.now() }); changed(); };
  const free = (p: string) => { let q = p; for (let i = 2; find(q); i++) q = p.replace(/(\.[^./]+)?$/, ` ${i}$1`); return q; };
  // put2: uploaded bytes; text-like files are kept as text so notes read back
  const put2 = (p: string, data: Buffer) => { v.set(p, /\.(md|txt|json|csv)$/i.test(p) ? { content: data.toString('utf8'), mtime: Date.now() } : { bytes: data, mtime: Date.now() }); };

  function json(res: ServerResponse, code: number, x: unknown) { res.statusCode = code; res.setHeader('Content-Type', 'application/json'); res.end(JSON.stringify(x)); }
  const raw = (req: IncomingMessage) => new Promise<Buffer>((ok) => { const c: Buffer[] = []; req.on('data', (d) => c.push(d)); req.on('end', () => ok(Buffer.concat(c))); });

  // handle: true when it answered. b = the parsed JSON body (unused for uploads, which read req themselves).
  return async function handle(p: string, m: string, url: URL, b: any, req: IncomingMessage, res: ServerResponse): Promise<boolean> {
    if (!p.startsWith('/api/vault')) return false;
    const path = url.searchParams.get('path') || '';
    const r = p.slice('/api/vault'.length);
    if (r === '' && m === 'GET') {
      const notes = [...v.keys()].filter((k) => k.endsWith('.md')).length;
      return json(res, 200, { root: dir || 'C:\\Users\\you\\Documents\\Orbit Vault', id: 'mockvault', notes, files: v.size - notes, folders: folders().size, bytes: 12345,
        sync: { on: sync, peers: sync ? [{ id: 'pc2', name: 'Laptop', lastSync: new Date(Date.now() - 40000).toISOString() }, { id: 'pc3', name: 'Studio Mac', lastSync: new Date(Date.now() - 200000).toISOString() }] : [] } }), true;
    }
    if (r === '/tree') return json(res, 200, { entries: [...[...folders()].map((f) => ({ path: f, kind: 'folder' })), ...[...v.keys()].map(entry)] }), true;
    if (r === '/note' && m === 'GET') { const k = find(path); return k ? json(res, 200, note(k)) : json(res, 404, { error: 'not found' }), true; }
    if (r === '/note' && m === 'PUT') {
      const k = find(path);
      if (b.ifHash === 'new' && k) return json(res, 409, { error: `${path} already exists` }), true;
      if (b.ifHash && b.ifHash !== 'new' && (!k || hash(k) !== b.ifHash)) return json(res, 409, { error: 'changed since it was read' }), true;
      write(k || path, String(b.content ?? ''));
      return json(res, 200, note(k || path)), true;
    }
    if (r === '/append') { const k = find(path) || path; const c = v.get(k)?.content || ''; write(k, `${c}${c && !c.endsWith('\n') ? '\n' : ''}${b.text}\n`); return json(res, 200, note(k)), true; }
    if (r === '/props') {
      const k = find(path); if (!k) return json(res, 404, { error: 'not found' }), true;
      if (b.ifHash && hash(k) !== b.ifHash) return json(res, 409, { error: 'changed since it was read' }), true;
      const f = fm(v.get(k)!.content!);
      for (const [x, y] of Object.entries(b.props || {})) { if (y === null) delete f.props[x]; else f.props[x] = y; }
      write(k, render(f.props, f.order, typeof b.body === 'string' ? `${b.body}\n` : f.body));
      return json(res, 200, note(k)), true;
    }
    if (r === '/folder') { v.set(`${path}/.keep`, { content: '', mtime: Date.now() }); v.delete(`${path}/.keep`); folders(); changed(); return json(res, 200, { ok: true }), true; }
    if (r === '/move') {
      const from = find(b.from); if (!from) { const kids = [...v.keys()].filter((k) => k.startsWith(`${b.from}/`)); for (const k of kids) { v.set(b.to + k.slice(b.from.length), v.get(k)!); v.delete(k); } changed(); return json(res, 200, { ok: true }), true; }
      v.set(b.to, { ...v.get(from)!, mtime: Date.now() }); v.delete(from); changed(); return json(res, 200, { ok: true }), true;
    }
    if (r === '/entry' && m === 'DELETE') { for (const k of [...v.keys()]) if (k === path || k.startsWith(`${path}/`)) v.delete(k); changed(); return json(res, 200, { ok: true }), true; }
    if (r === '/search') {
      const q = (url.searchParams.get('q') || '').trim();
      const tag = /^#(\S+)$/.exec(q)?.[1] || /^tag:(\S+)$/.exec(q)?.[1];
      const ks = [...v.keys()].filter((k) => base(k) !== '_database.json' && (tag ? (v.get(k)!.content && tagsOf(v.get(k)!.content!).some((t) => t.toLowerCase().startsWith(tag.toLowerCase())))
        : q.toLowerCase().replace(/"/g, '').split(/\s+/).filter(Boolean).every((wd) => `${k}\n${v.get(k)!.content || ''}`.toLowerCase().includes(wd))));
      return json(res, 200, { hits: ks.map((k) => hit(k, tag ? '' : q.replace(/"/g, '').split(/\s+/)[0] || '')).sort((a, x) => x.mtime - a.mtime) }), true;
    }
    if (r === '/tags') { const c = new Map<string, number>(); for (const it of v.values()) if (it.content) for (const t of tagsOf(it.content)) c.set(t, (c.get(t) || 0) + 1); return json(res, 200, { tags: [...c].map(([tag, count]) => ({ tag, count })).sort((a, x) => x.count - a.count) }), true; }
    if (r === '/recent') return json(res, 200, { hits: [...v.keys()].filter((k) => k.endsWith('.md')).map((k) => hit(k)).sort((a, x) => x.mtime - a.mtime).slice(0, Number(url.searchParams.get('limit')) || 12) }), true;
    if (r === '/file' && m === 'GET') {
      const k = find(path); if (!k) return json(res, 404, { error: 'not found' }), true;
      const it = v.get(k)!, ext = k.split('.').pop()!.toLowerCase();
      res.setHeader('Content-Type', ext === 'png' ? 'image/png' : ext === 'pdf' ? 'application/pdf' : 'text/plain; charset=utf-8');
      if (url.searchParams.get('download')) res.setHeader('Content-Disposition', `attachment; filename="${base(k)}"`);
      res.end(it.bytes ?? it.content ?? '');
      return true;
    }
    if (r === '/upload') {
      // X-Orbit-Name may be a relative path ("Trip/day 1.md"): its folders are kept. folder "/" = the vault's root.
      const name = cleanRel(decodeURIComponent(String(req.headers['x-orbit-name'] || 'file')));
      const folder = cleanRel(url.searchParams.get('folder') ?? '') || (url.searchParams.get('folder') === '/' ? '' : 'Files');
      const data = await raw(req);
      await new Promise((ok) => setTimeout(ok, 90 + Math.random() * 160)); // a little latency, so the progress panel shows
      if (!name || name.split('/').some((x) => x.startsWith('.'))) return json(res, 400, { error: "that file name can't be stored (hidden or invalid)" }), true;
      if (/fail/i.test(base(name))) return json(res, 400, { error: 'the mock refuses names with "fail" in them' }), true;
      const p2 = free(`${folder ? `${folder}/` : ''}${name}`);
      put2(p2, data); changed();
      return json(res, 200, entry(p2)), true;
    }
    if (r === '/import') {
      const data = await raw(req);
      await new Promise((ok) => setTimeout(ok, 900));
      const d = new Date(), pad = (n: number) => String(n).padStart(2, '0');
      const folder = cleanRel(url.searchParams.get('folder') ?? '') || `Imported/${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}${pad(d.getMinutes())}`;
      let files: { name: string; data: Buffer | null }[];
      try { files = unzip(data); } catch { return json(res, 400, { error: "that isn't a .zip file" }), true; }
      const skipped: { path: string; reason: string }[] = [];
      let imported = 0;
      for (const f of files) {
        const rel = cleanRel(f.name.replace(/ [0-9a-f]{32}(?=\.|\/|$)/g, '')); // Notion's ids go
        if (!rel || f.name.endsWith('/')) continue;
        if (rel.split('/').some((x) => x.startsWith('.'))) { if (!rel.startsWith('.obsidian/')) skipped.push({ path: f.name, reason: 'hidden' }); continue; }
        if (!f.data) { skipped.push({ path: f.name, reason: 'unsupported compression' }); continue; }
        put2(free(`${folder}/${rel}`), /\.md$/i.test(rel) ? Buffer.from(f.data.toString('utf8').replace(/%20[0-9a-f]{32}/g, '').replace(/ [0-9a-f]{32}(?=[\])|.])/g, '')) : f.data);
        imported++;
      }
      changed();
      return json(res, 200, { folder, imported, skipped }), true;
    }
    if (r === '/dbs' && m === 'GET') return json(res, 200, { dbs: dbs() }), true;
    if (r === '/dbs' && m === 'POST') { write(`${b.path}/_database.json`, JSON.stringify({ name: b.name, description: b.description, fields: b.fields }, null, 2)); return json(res, 200, dbs().find((d) => d.path === b.path)), true; }
    if (r === '/query') {
      let rs = rows(b.path);
      if (b.text) rs = rs.filter((x) => `${x.title} ${JSON.stringify(x.props)} ${v.get(x.path)!.content}`.toLowerCase().includes(String(b.text).toLowerCase()));
      return json(res, 200, { db: dbs().find((d) => d.path === b.path), rows: rs.sort((a, x) => x.mtime - a.mtime) }), true;
    }
    if (r === '/rows') { let p2 = `${b.db}/${String(b.title).replace(/[\\/:*?"<>|]/g, ' ')}.md`; for (let i = 2; find(p2); i++) p2 = `${b.db}/${b.title} ${i}.md`; write(p2, render(b.props || {}, [], b.body || '')); return json(res, 200, note(p2)), true; }
    if (r === '/settings' && m === 'GET') return json(res, 200, { dir, defaultDir: 'C:\\Users\\you\\Documents\\Orbit Vault', sync }), true;
    if (r === '/settings' && m === 'PUT') { if (typeof b.dir === 'string') dir = b.dir; if (typeof b.sync === 'boolean') sync = b.sync; return json(res, 200, { dir, defaultDir: 'C:\\Users\\you\\Documents\\Orbit Vault', sync }), true; }
    if (r === '/sync') return json(res, 200, { ok: true }), true;
    return json(res, 404, { error: 'not found' }), true;
  };
}
