<!-- SPDX-License-Identifier: GPL-3.0-or-later -->
<script lang="ts">
  // A small dialog over the Notes sheet: one text field (a name, a path) or just a question (confirm). Enter or
  // the primary button answers; Esc or a click outside cancels.
  import { onMount } from 'svelte';
  import { fade, fly } from 'svelte/transition';
  import { reduced } from '../lib/ui.svelte';

  let { title, text = '', value = $bindable(''), placeholder = '', ok = 'OK', danger = false, field = true, onanswer }:
    { title: string; text?: string; value?: string; placeholder?: string; ok?: string; danger?: boolean; field?: boolean; onanswer: (v: string | null) => void } = $props();
  const ms = (n: number) => (reduced() ? 0 : n);
  let box = $state<HTMLElement>(), input = $state<HTMLInputElement>();

  onMount(() => {
    const from = document.activeElement as HTMLElement | null;
    if (input) { input.focus(); const dot = value.lastIndexOf('.'); input.setSelectionRange(0, dot > 0 ? dot : value.length); }
    else box?.focus({ preventScroll: true });
    return () => { if (from?.isConnected) from.focus({ preventScroll: true }); };
  });
  function key(e: KeyboardEvent) {
    if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); onanswer(null); }
  }
  function submit(e: Event) { e.preventDefault(); if (!field || value.trim()) onanswer(field ? value.trim() : ''); }
</script>

<div class="ask" role="presentation" onpointerdown={(e) => { if (e.target === e.currentTarget) onanswer(null); }} transition:fade={{ duration: ms(140) }}>
  <div class="box" role="dialog" aria-modal="true" aria-label={title} tabindex="-1" bind:this={box} onkeydown={key} transition:fly={{ y: 16, duration: ms(220), opacity: 0 }}>
  <form class="fm" onsubmit={submit}>
    <h3>{title}</h3>
    {#if text}<p class="hint">{text}</p>{/if}
    {#if field}<input class="input" bind:this={input} bind:value {placeholder} spellcheck="false" autocomplete="off" />{/if}
    <div class="acts">
      <button type="button" class="btn sm ghost press" onclick={() => onanswer(null)}>Cancel</button>
      <button type="submit" class="btn sm press" class:primary={!danger} class:danger disabled={field && !value.trim()}>{ok}</button>
    </div>
  </form>
  </div>
</div>

<style>
  .ask { position: fixed; inset: 0; z-index: 70; background: color-mix(in srgb, var(--bg) 55%, transparent); backdrop-filter: blur(4px); display: flex; align-items: center; justify-content: center; padding: 16px; }
  .box { width: min(420px, 100%); padding: 18px; border-radius: 18px; background: var(--surface); border: 1px solid var(--line); box-shadow: 0 30px 70px -20px #000c; outline: none; }
  .fm { display: grid; gap: 10px; }
  h3 { font-size: 15px; font-weight: 600; }
  .acts { display: flex; justify-content: flex-end; gap: 8px; margin-top: 4px; }
</style>
