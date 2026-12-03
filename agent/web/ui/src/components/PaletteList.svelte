<!-- SPDX-License-Identifier: GPL-3.0-or-later -->
<script lang="ts">
  // The palette's results (lib/palette.svelte.ts), shared by the dashboard's palette (Palette.svelte) and the quick
  // launcher window (Launcher.svelte): a listbox the search field drives (aria-activedescendant = `${opt}-${i}`).
  // A click runs the row, hovering chooses it; the row waiting for its second Enter says so. lg: the launcher's
  // bigger rows; busy: the id of the item whose run is on its way (the launcher waits for it).
  import Icon from './Icon.svelte';
  import type { PaletteState } from '../lib/palette.svelte';

  let { pal, id, opt, empty, onrun, list = $bindable(), busy = '', lg = false }: {
    pal: PaletteState; id: string; opt: string; empty: string; onrun: (i: number) => void; list?: HTMLElement; busy?: string; lg?: boolean;
  } = $props();
</script>

<ul {id} role="listbox" aria-label="Results" bind:this={list} class:lg>
  {#each pal.items as it, i (it.id)}
    <!-- svelte-ignore a11y_click_events_have_key_events -->
    <li id="{opt}-{i}" role="option" aria-selected={i === pal.sel} aria-busy={busy === it.id || undefined} onclick={() => onrun(i)} onpointermove={() => pal.hover(i)}>
      <span class="ic">{#if busy === it.id}<span class="spin"></span>{:else}<Icon name={it.icon} size={lg ? 18 : 16} />{/if}</span>
      <span class="t"><b>{it.label}</b><small class:warn={pal.confirm === it.id}>{pal.confirm === it.id ? 'Press Enter again to confirm — this can’t be undone' : busy === it.id ? 'Working…' : it.sub || ''}</small></span>
      <span class="k">{it.k}</span>
    </li>
  {:else}
    <li class="none" role="option" aria-selected="false" aria-disabled="true">{empty}</li>
  {/each}
</ul>

<style>
  ul { list-style: none; padding: 6px; overflow: auto; }
  li { display: flex; align-items: center; gap: 12px; padding: 8px 10px; border-radius: 12px; cursor: pointer; }
  li[aria-selected='true'] { background: var(--raised-hover); }
  .ic { display: grid; place-items: center; width: 32px; height: 32px; border-radius: 10px; background: var(--surface); color: var(--text); flex: none; }
  .t { flex: 1; display: grid; min-width: 0; }
  .t b { font-weight: 500; font-size: 14px; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .t small { color: var(--muted); font-size: var(--fs-meta); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .t small.warn { color: var(--warn); }
  .k { font-size: 11px; color: var(--faint); }
  .none { color: var(--muted); cursor: default; justify-content: center; padding: 18px; }
  /* the launcher (Launcher.svelte): 48 px rows; it sizes the list to its window (at most 560 px, less on a short
     screen) and the list scrolls in what is left */
  .lg { padding: 6px 8px; scrollbar-width: thin; }
  .lg li { min-height: 48px; padding: 7px 10px; }
  .lg .ic { width: 34px; height: 34px; }
  .lg .t b { font-size: 15px; }
  .lg .none { min-height: 0; padding: 14px; font-size: 13px; }
</style>
