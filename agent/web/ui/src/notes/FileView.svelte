<!-- SPDX-License-Identifier: GPL-3.0-or-later -->
<script lang="ts">
  // A file of the vault (anything but a note): a preview for images, its size and age, download, rename, delete.
  // Everything in the vault is on every paired PC, so this is also how files move between them.
  import Icon from '../components/Icon.svelte';
  import { isImagePath } from '../lib/markdown';
  import { baseName, extOf, fileIcon, fileUrl, fmtSize, fmtWhen, parentOf, vault, type Entry } from '../lib/notes.svelte';
  import { toast } from '../lib/ui.svelte';

  type AskFn = (o: { title: string; text?: string; value?: string; ok?: string; danger?: boolean; field?: boolean }) => Promise<string | null>;
  let { entry, onopen, ongone, ask }: { entry: Entry; onopen: (p: string) => void; ongone: (newPath?: string) => void; ask: AskFn } = $props();
  const crumbs = $derived(parentOf(entry.path) ? parentOf(entry.path).split('/') : []);
  const img = $derived(isImagePath(entry.path));
  let broken = $state(false);
  $effect(() => { void entry.path; broken = false; });

  async function rename() {
    const v = await ask({ title: 'Rename file', text: 'A path moves it to another folder.', value: entry.path, ok: 'Rename' });
    if (!v || v === entry.path) return;
    try { await vault.move(entry.path, v); ongone(v); } catch (e) { toast((e as Error).message, { error: true }); }
  }
  async function remove() {
    const v = await ask({ title: `Delete ${baseName(entry.path)}?`, text: 'It moves to the vault’s .trash folder on this PC, and is deleted on your other PCs.', ok: 'Delete', danger: true, field: false });
    if (v === null) return;
    try { await vault.del(entry.path); toast('Moved to the trash'); ongone(); } catch (e) { toast((e as Error).message, { error: true }); }
  }
</script>

<div class="fv nview">
  <div class="bar">
    <nav class="crumb" aria-label="Folder">{#each crumbs as c, i (i)}<button type="button" onclick={() => onopen(crumbs.slice(0, i + 1).join('/'))}>{c}</button><span aria-hidden="true">/</span>{:else}<span class="root">Vault</span>{/each}</nav>
    <button type="button" class="ib sm press" onclick={rename} aria-label="Rename or move" title="Rename or move"><Icon name="edit" size={16} /></button>
    <button type="button" class="ib sm press" onclick={remove} aria-label="Delete" title="Delete"><Icon name="trash" size={16} /></button>
  </div>
  <h1>{baseName(entry.path)}</h1>
  <p class="meta">{extOf(entry.path).toUpperCase() || 'File'} · {fmtSize(entry.size)}{entry.mtime ? ` · ${fmtWhen(entry.mtime)}` : ''}</p>
  {#if img && !broken}
    <a class="pv" href={fileUrl(entry.path)} target="_blank" rel="noopener"><img src={fileUrl(entry.path)} alt={baseName(entry.path)} onerror={() => (broken = true)} /></a>
  {:else}
    <div class="ph"><Icon name={fileIcon(entry)} size={40} stroke={1.5} /><span>{extOf(entry.path).toUpperCase() || 'File'} · {fmtSize(entry.size)}</span></div>
  {/if}
  <div class="acts">
    <a class="btn primary press" href={fileUrl(entry.path, true)} download={baseName(entry.path)}><Icon name="download" size={16} />Download</a>
    <a class="btn press" href={fileUrl(entry.path)} target="_blank" rel="noopener"><Icon name="external" size={16} />Open</a>
  </div>
  <p class="hint">On all your paired PCs, in the vault folder under <span class="mono">{entry.path}</span>. Link it from a note with <span class="mono">![[{baseName(entry.path)}]]</span>.</p>
</div>

<style>
  .fv { display: grid; gap: 12px; }
  .bar { display: flex; align-items: center; gap: 4px; }
  .crumb { flex: 1; min-width: 0; display: flex; align-items: center; gap: 2px; color: var(--muted); font-size: var(--fs-meta); white-space: nowrap; overflow: hidden; }
  .crumb button { padding: 3px 5px; border-radius: 6px; color: inherit; }
  .crumb button:hover { background: var(--raised); color: var(--text); }
  .crumb span { color: var(--faint); }
  .crumb .root { padding: 3px 5px; }
  h1 { font-size: 22px; font-weight: 660; letter-spacing: -.015em; overflow-wrap: anywhere; }
  .meta { color: var(--muted); font-size: 13px; margin-top: -8px; }
  .pv { display: block; border-radius: 14px; overflow: hidden; background: var(--surface); border: 1px solid var(--line); justify-self: start; max-width: 100%; }
  .pv img { max-width: 100%; max-height: 62vh; object-fit: contain; min-width: 120px; min-height: 80px; image-rendering: auto; }
  .ph { display: grid; place-content: center; justify-items: center; gap: 10px; height: 180px; border-radius: 14px; background: var(--surface); border: 1px solid var(--line); color: var(--faint); font-size: 12.5px; }
  .acts { display: flex; gap: 8px; flex-wrap: wrap; }
  a.btn { text-decoration: none; color: inherit; }
  a.btn.primary { color: var(--accent-text); }
</style>
