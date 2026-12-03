<!-- SPDX-License-Identifier: GPL-3.0-or-later -->
<script lang="ts">
  // A full-surface sheet (settings, shortcuts, player…): slides up over Home inside a View Transition
  // (app.css vt-sheet); Esc or the back button closes it. Focus moves in and is restored on close.
  import { onMount, type Snippet } from 'svelte';
  import Icon from './Icon.svelte';
  import { closeSheet } from '../lib/ui.svelte';

  let { title, children, tools, onback, wide = false }: { title: string; children: Snippet; tools?: Snippet; onback?: () => void; wide?: boolean } = $props(); // wide: up to 1040 px (Settings' sidebar)
  let el: HTMLElement;
  onMount(() => {
    const from = document.activeElement as HTMLElement | null;
    (el.querySelector<HTMLElement>('[autofocus]') || el).focus({ preventScroll: true });
    return () => { if (from?.isConnected) from.focus({ preventScroll: true }); };
  });
</script>

<div class="sheet" class:wide role="dialog" aria-modal="true" aria-label={title} tabindex="-1" bind:this={el}>
  <header>
    <button type="button" class="ib back press" onclick={() => (onback ? onback() : closeSheet())} aria-label="Back" title="Back · Esc"><Icon name="chevron_left" size={20} /></button>
    <h2>{title}</h2>
    {#if tools}<div class="tools">{@render tools()}</div>{/if}
  </header>
  <div class="body">{@render children()}</div>
</div>

<style>
  .sheet {
    position: fixed; inset: 0; z-index: 40; display: flex; flex-direction: column; background: var(--bg); view-transition-name: vt-sheet; outline: none;
  }
  header { display: flex; align-items: center; gap: 6px; padding: 12px var(--pad) 8px; max-width: 720px; width: 100%; margin: 0 auto; }
  h2 { flex: 1; font-size: 17px; font-weight: 600; }
  .tools { display: flex; gap: 6px; }
  .body { flex: 1; overflow: auto; scrollbar-gutter: stable; scrollbar-width: thin; scrollbar-color: var(--line) transparent; }
  .body > :global(*) { max-width: 720px; margin: 0 auto; padding: 0 var(--pad) 32px; }
  .wide header, .wide .body > :global(*) { max-width: 1040px; }
</style>
