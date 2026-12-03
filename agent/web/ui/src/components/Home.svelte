<!-- SPDX-License-Identifier: GPL-3.0-or-later -->
<script lang="ts">
  // Home: header, call card, Shortcuts (large tiles, pin anything), the device grid (hosts span two rows, their accessories one, packed beside
  // them) and the mini player. Reorders animate (FLIP); new devices fade + scale in.
  import { cubicOut } from 'svelte/easing';
  import { fade, scale } from 'svelte/transition';
  import CallCard from './CallCard.svelte';
  import DeviceTile from './DeviceTile.svelte';
  import Header from './Header.svelte';
  import Icon from './Icon.svelte';
  import Shortcuts from './Shortcuts.svelte';
  import LeaveCard from './LeaveCard.svelte'; // leave prep
  import Transfers from './Transfers.svelte'; // PROTOCOL 43
  import TimeBar from './TimeBar.svelte'; // --- timers/focus (PROTOCOL 25) ---
  import { homeList, isAcc, kindIcon, metaLine, nameOf } from '../lib/devices';
  import { masonry } from '../lib/layout';
  import { host } from '../lib/session.svelte';
  import { allowLan, conn, devices, extra, live, mods, selfId } from '../lib/store.svelte';
  import { openDevice, openSheet, reduced } from '../lib/ui.svelte';

  const lists = $derived(homeList(devices(), selfId()));
  let showOther = $state(false), lanBusy = $state(false);
  const calls = $derived(mods().calls ? [...live.calls, ...(extra.endedCall && !live.calls.some((c) => c.phoneId === extra.endedCall!.phoneId) ? [extra.endedCall] : [])] : []);
  const ms = (n: number) => (reduced() ? 0 : n);

  // Tiles have fixed heights (hosts 172, accessories 60), so the grid is computed, not measured: positions are
  // transforms that glide when the order changes. A width change (resize) moves tiles without animating.
  const H_HOST = 172, H_ACC = 60;
  let gw = $state(0), still = $state(true), lastW = 0;
  const lay = $derived(masonry(lists.clusters.map((c) => c.map((d) => ({ id: d.id, h: isAcc(d) ? H_ACC : H_HOST }))), gw, 150, 10));
  const byKey = $derived(new Map(lists.main.map((d) => [d.id, d])));
  $effect(() => {
    if (gw === lastW) return;
    lastW = gw;
    still = true;
    const r = requestAnimationFrame(() => requestAnimationFrame(() => (still = false)));
    return () => cancelAnimationFrame(r);
  });
  // new tiles fade + scale in (the `scale` property, so it composes with the position transform)
  function pop(_: Element, { delay = 0 } = {}) {
    return { delay, duration: ms(280), easing: cubicOut, css: (t: number) => `opacity: ${t}; scale: ${0.9 + 0.1 * t}` };
  }
</script>

<Header />

{#each calls as c (c.phoneId)}
  <div class="callw" in:scale={{ start: 0.94, duration: ms(260) }} out:fade={{ duration: ms(300) }}><CallCard call={c} /></div>
{/each}

{#if live.config.lanPrompt}
  <section class="lan" transition:fade={{ duration: ms(200) }} aria-labelledby="lan-h">
    <span class="li"><Icon name="wifi" size={18} /></span>
    <div><h2 id="lan-h">Allow Orbit on your home network?</h2>
      <p>{host.Here} has no Tailscale, so your phone reaches it over your Wi-Fi (encrypted, paired devices only). {host.lanAsk[0].toUpperCase() + host.lanAsk.slice(1)}.</p></div>
    <button type="button" class="btn sm primary press" disabled={lanBusy} onclick={async () => { lanBusy = true; await allowLan(); lanBusy = false; }}>Allow</button>
  </section>
{/if}

<TimeBar /><!-- timers/focus (PROTOCOL 25) -->
<LeaveCard /><!-- leave prep -->
<Transfers /><!-- file transfers, PROTOCOL 43 -->
<Shortcuts />

<h2 class="label dh" id="dev-h">Devices</h2>
{#if !conn.loaded}
  <div class="sk-grid" aria-busy="true" aria-label="Loading devices">
    {#each [0, 1, 2, 3] as i (i)}<div class="sk"></div>{/each}
  </div>
{:else}
  <div class="grid" class:still bind:clientWidth={gw} style:height={`${lay.height}px`} role="group" aria-labelledby="dev-h">
    {#if gw > 0}
      {#each lay.items as it, i (it.id)}
        {@const d = byKey.get(it.id)}
        {#if d}
          <div class="cell" style:width={`${it.w}px`} style:height={`${it.h}px`} style:transform={`translate(${it.x}px, ${it.y}px)`} in:pop={{ delay: ms(Math.min(i, 8) * 30) }}>
            <DeviceTile {d} index={i} />
          </div>
        {/if}
      {/each}
    {/if}
  </div>
  {#if lists.main.length <= 1}
    <div class="empty" in:fade>
      <p><b>Only {host.here} so far.</b> Pair your phone to ring it, see its battery and send it files; pair your other PCs to wake and lock them from here.</p>
      <button type="button" class="btn primary press" onclick={() => openSheet('settings', 'pair')}><Icon name="qr" size={16} />Pair a device</button>
    </div>
  {/if}
  {#if lists.other.length}
    <button type="button" class="more press" aria-expanded={showOther} onclick={() => (showOther = !showOther)}>
      Other on your tailnet ({lists.other.length})<Icon name={showOther ? 'chevron_up' : 'chevron_down'} size={14} />
    </button>
    {#if showOther}
      <ul class="other" transition:fade={{ duration: ms(160) }}>
        {#each lists.other as d (d.id)}
          <li><button type="button" class="orow press" onclick={() => openDevice(d.id)}>
            <Icon name={kindIcon(d)} size={16} /><span>{nameOf(d)}</span><small>{metaLine(d)}</small>
          </button></li>
        {/each}
      </ul>
    {/if}
  {/if}
{/if}

<style>
  .callw { margin-bottom: 12px; }
  .lan { display: flex; flex-wrap: wrap; align-items: center; gap: 10px 12px; padding: 12px 14px; margin-bottom: 12px; border-radius: var(--r-card); background: var(--surface); border: 1px solid color-mix(in srgb, var(--live) 30%, var(--line)); }
  .lan > div { flex: 1 1 200px; }
  .lan h2 { font-size: 14px; font-weight: 600; }
  .lan p { font-size: var(--fs-meta); color: var(--muted); margin-top: 2px; }
  .li { display: grid; place-items: center; width: 34px; height: 34px; border-radius: 11px; background: var(--raised); color: var(--live); }
  .dh { margin-top: 18px; font-size: var(--fs-meta); }
  .grid { position: relative; margin-top: 8px; }
  .cell {
    position: absolute; top: 0; left: 0; min-width: 0;
    transition: transform var(--dur-smooth) var(--ease-smooth), width var(--dur-smooth) var(--ease-smooth);
  }
  .still .cell { transition: none; }
  .sk-grid { display: grid; gap: 10px; margin-top: 8px; grid-template-columns: repeat(auto-fill, minmax(150px, 1fr)); }
  .sk { height: 172px; border-radius: var(--r-tile); background: var(--surface); animation: sk 1.2s ease-in-out infinite alternate; }
  @keyframes sk { to { opacity: .5; } }
  .empty { margin-top: 16px; padding: 16px; border-radius: var(--r-card); border: 1px dashed var(--line); display: grid; gap: 12px; justify-items: start; color: var(--muted); font-size: 13px; }
  .empty b { color: var(--text); font-weight: 600; }
  .more { display: flex; align-items: center; gap: 6px; margin: 16px auto 0; color: var(--muted); font-size: 13px; padding: 6px 10px; border-radius: 10px; }
  .more:hover { background: var(--surface); color: var(--text); }
  .other { list-style: none; padding: 0; margin-top: 6px; display: grid; gap: 2px; }
  .orow { display: flex; align-items: center; gap: 10px; width: 100%; padding: 8px 10px; border-radius: 10px; color: var(--muted); }
  .orow:hover { background: var(--surface); color: var(--text); }
  .orow span { color: var(--text); font-weight: 500; }
  .orow small { margin-left: auto; font-size: var(--fs-meta); }
</style>
