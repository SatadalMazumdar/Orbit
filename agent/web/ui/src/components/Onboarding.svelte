<!-- SPDX-License-Identifier: GPL-3.0-or-later -->
<script lang="ts">
  // First run. Windows / macOS (GET /api/setup answers with that platform): the setup slideshow (setup/Setup.svelte,
  // docs/ONBOARDING.md). Linux / --demo / an agent without the setup API: three steps at most: welcome → pair your
  // phone → done. Modules ask for nothing until switched on. Until the agent answers, the boot JSON's os guesses.
  import { onMount } from 'svelte';
  import { fade, fly } from 'svelte/transition';
  import Setup from './setup/Setup.svelte';
  import { desktopSetup, getSetup, type SetupInfo } from '../lib/setup';
  import Icon from './Icon.svelte';
  import OrbitRing from './OrbitRing.svelte';
  import PairCode from './PairCode.svelte';
  import { KG, save } from '../lib/prefs';
  import { host, session } from '../lib/session.svelte';
  import { closeSheet, openGuide, reduced, setOnboarded } from '../lib/ui.svelte';
  import type { RingModel } from '../lib/ring';

  let step = $state(0), paired = $state('');
  let flow = $state<'setup' | 'old'>(desktopSetup(session.boot?.os) ? 'setup' : 'old'), info = $state<SetupInfo | null>(null);
  onMount(() => {
    const ctl = new AbortController();
    getSetup(ctl.signal).then((r) => {
      if (r && desktopSetup(r.platform)) { info = r; if (step === 0) flow = 'setup'; } // never yank the old flow away mid-way
      else flow = 'old';
    }).catch(() => {}); // no answer (yet): keep the guess; the slideshow checks again itself
    return () => ctl.abort();
  });
  const ms = (n: number) => (reduced() ? 0 : n);
  // three demo rings that light up one after another
  let lit = $state(0);
  $effect(() => { if (step !== 0) return; const t = setInterval(() => (lit = Math.min(3, lit + 1)), 450); return () => clearInterval(t); });
  const demo = (on: boolean, fill: number, charging = false): RingModel => ({ fill, tone: on ? 'live' : 'off', thin: false, charging: on && charging, online: on, level: fill * 100, label: '' });
  // this version's notes count as seen: What's new is for updates, not the first run
  function done() { setOnboarded(); save(KG.seenVersion, session.boot?.version || ''); }
  function finish() { done(); closeSheet(); }
  function quick() { done(); openGuide('first'); }
</script>

{#if flow === 'setup'}
<Setup {info} />
{:else}
<div class="ob" role="dialog" aria-modal="true" aria-label="Welcome to Orbit">
  <div class="dots" aria-hidden="true">{#each [0, 1, 2] as i (i)}<i class:on={i <= step}></i>{/each}</div>
  {#key step}
    <div class="pane" in:fly={{ x: 30, duration: ms(300), delay: ms(120) }} out:fade={{ duration: ms(100) }}>
      {#if step === 0}
        <div class="rings">
          <OrbitRing ring={demo(lit > 0, 1)} icon="pc" size={64} />
          <OrbitRing ring={demo(lit > 1, 0.64, true)} icon="phone" size={84} hero />
          <OrbitRing ring={demo(lit > 2, 0.8)} icon="laptop" size={64} />
        </div>
        <h1>Your devices, in orbit</h1>
        <p class="muted">Wake, lock and ring your PCs and phones, see their batteries live, send files and control music — from {host.here}’s {host.tray}.</p>
        <button type="button" class="btn primary wide press" onclick={() => (step = 1)}>Get started<Icon name="arrow_right" size={16} /></button>
      {:else if step === 1}
        <h1>Pair your phone</h1>
        <p class="muted">Open Orbit on your phone → Add → Scan QR. Your phone gets its own key for {host.here}.</p>
        <div class="card"><PairCode auto onpaired={(n) => { paired = n; setTimeout(() => (step = 2), 900); }} /></div>
        <button type="button" class="btn ghost wide press" onclick={() => (step = 2)}>Later</button>
      {:else}
        <span class="done"><Icon name="check" size={30} stroke={3} /></span>
        <h1>{paired ? `${paired} is in orbit` : 'You’re set'}</h1>
        <p class="muted">Press <kbd>{host.mod}</kbd> <kbd>K</kbd> or just type to run anything (“lock laptop”, “sleep desk in 30”). Calls, notifications and remote are modules: turn them on in Settings when you want them.</p>
        <button type="button" class="btn primary wide press" onclick={finish}>Open Orbit</button>
        <button type="button" class="btn ghost wide press" onclick={quick}><Icon name="play" size={16} />See what Orbit can do</button>
      {/if}
    </div>
  {/key}
</div>
{/if}

<style>
  .ob { position: fixed; inset: 0; z-index: 50; background: var(--bg); display: grid; place-items: center; padding: 24px 20px; view-transition-name: vt-sheet; }
  .dots { position: absolute; top: 18px; display: flex; gap: 6px; }
  .dots i { width: 6px; height: 6px; border-radius: 3px; background: var(--line); transition: width var(--dur-smooth) var(--ease-smooth), background-color var(--dur-smooth); }
  .dots i.on { background: var(--live); width: 18px; }
  .pane { width: min(380px, 100%); display: grid; justify-items: center; gap: 14px; text-align: center; }
  .rings { display: flex; align-items: center; gap: 18px; margin-bottom: 8px; }
  h1 { font-size: 22px; font-weight: 600; letter-spacing: -.01em; }
  .muted { font-size: 14px; line-height: 1.5; }
  .card { width: 100%; border-radius: var(--r-card); background: var(--surface); }
  .done { display: grid; place-items: center; width: 64px; height: 64px; border-radius: 50%; background: var(--live); color: var(--accent-text); animation: pop var(--dur-bouncy) var(--ease-bouncy); }
  @keyframes pop { from { transform: scale(.3); opacity: 0; } }
</style>
