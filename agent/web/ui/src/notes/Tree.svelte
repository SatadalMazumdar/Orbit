<!-- SPDX-License-Identifier: GPL-3.0-or-later -->
<script lang="ts">
  // The vault's folder tree in the sidebar: one row per visible entry. Folders open and close (kept by path) and
  // show how much is in them; the open note is marked. Keys: ↑ ↓ move, → opens a folder, ← closes it or goes to
  // its parent, Enter opens, Home / End jump. Rows are drop targets for imports (data-drop = the folder).
  import Icon from '../components/Icon.svelte';
  import { countItems, fileIcon, flattenTree, labelOf, parentOf, treeKey, type TreeNode } from '../lib/notes.svelte';

  let { nodes, cur, open, dbs = [], drop = null, onpick, ontoggle }:
    { nodes: TreeNode[]; cur: string; open: Record<string, boolean>; dbs?: string[]; drop?: string | null; onpick: (p: string) => void; ontoggle: (p: string, on: boolean) => void } = $props();

  const rows = $derived(flattenTree(nodes, open));
  const dbSet = $derived(new Set(dbs.map((d) => d.toLowerCase())));
  let focused = $state(''), ul = $state<HTMLElement>();
  // the row Tab lands on: the last focused one, else the open note, else the first
  const tab = $derived(rows.some((r) => r.node.entry.path === focused) ? focused : rows.some((r) => r.node.entry.path === cur) ? cur : rows[0]?.node.entry.path);

  function key(e: KeyboardEvent, i: number) {
    if (e.ctrlKey || e.metaKey || e.altKey) return;
    const r = treeKey(rows, i, e.key, open);
    if (!r) return;
    e.preventDefault(); e.stopPropagation();
    if (r.toggle) ontoggle(r.toggle.path, r.toggle.on);
    if (r.focus !== undefined) { const p = rows[r.focus].node.entry.path; focused = p; ul?.querySelector<HTMLElement>(`[data-i="${r.focus}"]`)?.focus(); }
  }
  function click(e: MouseEvent, n: TreeNode) {
    const dir = n.entry.kind === 'folder';
    if (dir && (e.target as HTMLElement).closest('.tw')) { ontoggle(n.entry.path, !open[n.entry.path]); return; }
    if (dir) ontoggle(n.entry.path, true);
    onpick(n.entry.path);
  }
</script>

<ul class="tr" role="tree" aria-label="Notes and files" bind:this={ul}>
  {#each rows as r, i (r.node.entry.path)}
    {@const n = r.node}
    {@const dir = n.entry.kind === 'folder'}
    {@const target = dir ? n.entry.path : parentOf(n.entry.path)}
    <li role="none">
      <button type="button" class="r" class:on={cur === n.entry.path} class:drop={drop !== null && dir && drop === n.entry.path} style:--d={r.depth} role="treeitem" aria-level={r.depth + 1}
        aria-selected={cur === n.entry.path} aria-expanded={dir ? !!open[n.entry.path] : undefined} tabindex={tab === n.entry.path ? 0 : -1} data-i={i} data-drop={target}
        title={n.entry.path} onclick={(e) => click(e, n)} onkeydown={(e) => key(e, i)} onfocus={() => (focused = n.entry.path)}>
        <span class="tw" class:open={dir && open[n.entry.path]}>{#if dir}<Icon name="chevron_right" size={13} />{/if}</span>
        <Icon name={dir && dbSet.has(n.entry.path.toLowerCase()) ? 'database' : fileIcon(n.entry)} size={15} />
        <span class="nm">{labelOf(n.entry)}</span>
        {#if dir}{@const c = countItems(n)}{#if c}<small>{c}</small>{/if}{/if}
      </button>
    </li>
  {/each}
</ul>

<style>
  .tr { list-style: none; padding: 0; margin: 0; display: grid; gap: 1px; }
  .r { position: relative; display: flex; align-items: center; gap: 7px; width: 100%; height: 30px; padding: 0 8px 0 calc(2px + var(--d) * 14px); border-radius: 8px; font-size: 13.5px; color: var(--text); text-align: left; transition: background-color 120ms ease-out; }
  .r:hover { background: var(--raised); }
  .r.on { background: var(--raised-hover); font-weight: 500; }
  .r.on::before { content: ''; position: absolute; left: 0; top: 7px; bottom: 7px; width: 3px; border-radius: 3px; background: var(--live); }
  .r.drop { background: color-mix(in srgb, var(--live) 16%, var(--surface)); box-shadow: inset 0 0 0 1.5px var(--live); }
  .r:focus-visible { outline-offset: -2px; }
  .r > :global(svg) { color: var(--muted); }
  .r.on > :global(svg) { color: var(--live); }
  .tw { display: grid; place-items: center; width: 18px; height: 22px; margin-left: 2px; border-radius: 5px; color: var(--faint); flex: none; transition: transform 140ms ease-out; }
  .tw:not(:empty):hover { background: var(--raised-hover); color: var(--text); }
  .tw.open { transform: rotate(90deg); }
  @media (prefers-reduced-motion: reduce) { .tw { transition: none; } }
  .nm { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  small { color: var(--faint); font-size: 11.5px; font-weight: 400; }
</style>
