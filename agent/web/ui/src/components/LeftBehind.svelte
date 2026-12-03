<!-- SPDX-License-Identifier: GPL-3.0-or-later -->
<script lang="ts">
  // Left-behind alert (PROTOCOL 32): full screen over everything while one is open; the PC beeps until it is
  // dismissed here or on any other device. "It's with me / I know where" clears it everywhere; "Snooze all 1 h"
  // silences new ones on every device (going in and out of range).
  import { post } from '../lib/api';
  import { dismissLeftBehind, lb } from '../lib/leftbehind.svelte';
  import Icon from './Icon.svelte';

  const a = $derived(lb.alerts[0]);
  const ago = (at: string) => {
    const m = Math.max(0, Math.round((Date.now() - Date.parse(at)) / 60000));
    return m < 1 ? 'just now' : m < 60 ? `${m} min ago` : `${Math.round(m / 60)} h ago`;
  };
  const map = $derived(a?.lat != null && a?.lon != null ? `https://www.google.com/maps/search/?api=1&query=${a.lat},${a.lon}` : '');

  // the native window covers the whole monitor while an alert shows, and goes back after
  let full = false;
  $effect(() => {
    const want = !!a;
    if (want === full) return;
    full = want;
    post('/api/app/window', { mode: want ? 'full' : 'normal' }).catch(() => {});
  });
</script>

{#if a}
  <div class="lb" role="alertdialog" aria-modal="true" aria-labelledby="lb-title" aria-describedby="lb-text">
    <div class="pulse" aria-hidden="true"><Icon name={a.kind === 'phone' ? 'phone' : 'headphones'} size={56} /></div>
    <h1 id="lb-title">{a.item} left behind</h1>
    <p id="lb-text">
      {#if a.why}{a.why}<br />{/if}
      Last seen {a.place || 'nearby'} · {ago(a.at)}{#if a.ownerName} · noticed by {a.ownerName}{/if}
      {#if lb.alerts.length > 1}<br />and {lb.alerts.length - 1} more{/if}
    </p>
    <div class="row">
      <button type="button" class="btn primary big press" disabled={lb.busy} onclick={() => dismissLeftBehind(a.id)}>
        <Icon name="check" size={20} />It's with me / I know where
      </button>
      <button type="button" class="btn big press" disabled={lb.busy} onclick={() => dismissLeftBehind('*', true)}>
        <Icon name="moon" size={20} />Snooze all 1 h
      </button>
      {#if map}<a class="btn big press" href={map} target="_blank" rel="noopener noreferrer"><Icon name="map_pin" size={20} />Map</a>{/if}
    </div>
    <small>Dismissing here stops the alert on every device.</small>
  </div>
{/if}

<style>
  .lb {
    position: fixed; inset: 0; z-index: 200; display: flex; flex-direction: column; align-items: center; justify-content: center;
    gap: 18px; padding: 32px; text-align: center; color: var(--text);
    background: color-mix(in srgb, var(--bad) 22%, var(--bg));
  }
  .pulse {
    display: grid; place-items: center; width: 120px; height: 120px; border-radius: 50%; color: var(--bad);
    background: color-mix(in srgb, var(--bad) 18%, var(--raised)); animation: pulse 1.5s ease-out infinite;
  }
  h1 { margin: 0; font-size: clamp(28px, 5vw, 48px); line-height: 1.1; }
  p { margin: 0; color: var(--muted); font-size: 18px; }
  .row { display: flex; flex-wrap: wrap; justify-content: center; gap: 12px; margin-top: 8px; }
  .big { min-height: 52px; padding: 0 22px; font-size: 16px; gap: 8px; text-decoration: none; }
  small { color: var(--muted); }
  @keyframes pulse { 0% { box-shadow: 0 0 0 0 color-mix(in srgb, var(--bad) 45%, transparent); } 100% { box-shadow: 0 0 0 36px transparent; } }
  @media (prefers-reduced-motion: reduce) { .pulse { animation: none; } }
</style>
