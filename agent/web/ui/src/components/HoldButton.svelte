<!-- SPDX-License-Identifier: GPL-3.0-or-later -->
<script lang="ts">
  // Hold to confirm (only where Undo is impossible: sign out, hibernate, unpair, some shortcuts): press and hold
  // for 600 ms with the pointer, or hold Enter/Space. A short press explains itself instead of running.
  import type { Snippet } from 'svelte';
  import { toast } from '../lib/ui.svelte';

  let { onconfirm, label, cls = 'btn', ms = 600, disabled = false, children }: {
    onconfirm: () => void; label: string; cls?: string; ms?: number; disabled?: boolean; children: Snippet;
  } = $props();

  let holding = $state(false), t = 0, done = false;
  function start() {
    if (disabled || holding) return;
    holding = true;
    done = false;
    t = window.setTimeout(() => { done = true; holding = false; onconfirm(); }, ms);
  }
  function end(hint = true) {
    if (!holding) return;
    clearTimeout(t);
    holding = false;
    if (!done && hint) toast(`Hold to ${label.toLowerCase()}`, { ms: 1800 });
  }
  function key(e: KeyboardEvent) {
    if (e.key !== 'Enter' && e.key !== ' ') return;
    e.preventDefault();
    if (e.type === 'keydown' && !e.repeat) start();
    if (e.type === 'keyup') end();
  }
</script>

<button type="button" class="{cls} hold press" class:holding {disabled} style:--hold={`${ms}ms`} aria-label={`Hold to ${label.toLowerCase()}`}
  title={`Hold to ${label.toLowerCase()}`} onpointerdown={(e) => { if (e.button === 0) start(); }} onpointerup={() => end()}
  onpointerleave={() => end(false)} onpointercancel={() => end(false)} onkeydown={key} onkeyup={key}
  oncontextmenu={(e) => e.preventDefault()}>
  <i class="fill" aria-hidden="true"></i>{@render children()}
</button>

<style>
  .hold { position: relative; overflow: hidden; isolation: isolate; touch-action: none; }
  .fill {
    position: absolute; inset: 0; z-index: -1; background: color-mix(in srgb, var(--danger) 30%, transparent);
    transform: scaleX(0); transform-origin: left; transition: transform 160ms ease-out;
  }
  .holding .fill { transform: scaleX(1); transition: transform var(--hold) linear; }
</style>
