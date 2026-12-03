<!-- SPDX-License-Identifier: GPL-3.0-or-later -->
<script lang="ts">
  // Now playing on one device (PROTOCOL 22): art, title, previous / play-pause / next, a seek bar (click or
  // arrows when the track can seek) and the output (PCs: pick from a menu; phones: opens the switcher there).
  import Icon from './Icon.svelte';
  import Menu from './Menu.svelte';
  import { fmtMs, mediaPos, safeArt, seekTo } from '../lib/core';
  import { isSelf, nameOf } from '../lib/devices';
  import { api, enc } from '../lib/api';
  import { extra, live, media, selfId } from '../lib/store.svelte';
  import { toast } from '../lib/ui.svelte';
  import type { Device } from '../lib/types';

  let { d, big = false, showDevice = false }: { d: Device; big?: boolean; showDevice?: boolean } = $props();

  const m = $derived(d.media || {});
  const playing = $derived(m.state === 'playing');
  const art = $derived(safeArt(m.art));
  const dur = $derived(Number(m.durationMs) || 0);
  // position: extrapolated from the sample while playing (server clock), ticking once a second
  const pos = $derived.by(() => { void extra.tick; return mediaPos(m, Date.now() - live.skew); });
  const title = $derived(String(m.title || m.app || 'Playing'));
  const sub = $derived([m.artist, showDevice ? nameOf(d) : m.title && m.app ? m.app : ''].filter(Boolean).join(' · '));

  function seekClick(e: MouseEvent) {
    const r = (e.currentTarget as HTMLElement).getBoundingClientRect();
    const v = r.width ? seekTo(m, (e.clientX - r.left) / r.width) : null;
    if (v != null) media(d, 'seek', { positionMs: v });
  }
  function seekKey(e: KeyboardEvent) {
    const to = ({ ArrowLeft: pos - 10000, ArrowDown: pos - 10000, ArrowRight: pos + 10000, ArrowUp: pos + 10000, Home: 0, End: dur - 1000 } as Record<string, number>)[e.key];
    const v = to == null || !dur ? null : seekTo(m, to / dur);
    if (v == null) return;
    e.preventDefault();
    if (!e.repeat) media(d, 'seek', { positionMs: v });
  }

  let outs = $state<{ id: string; name: string; default?: boolean }[] | null>(null), outBtn = $state<HTMLElement>();
  async function output() {
    if (d.source === 'report') return media(d, 'output_picker');
    const path = isSelf(d, selfId()) ? '/api/audio/outputs' : `/api/devices/${enc(d.id)}/audio/outputs`;
    try {
      const r = await api(path);
      outs = (Array.isArray(r.outputs) ? r.outputs : []).filter((o: { id?: unknown }) => typeof o.id === 'string');
      if (!outs!.length) { outs = null; toast(`No outputs to choose on ${nameOf(d)}`, { error: true }); }
    } catch (e) { toast((e as Error).message, { error: true }); }
  }
  async function pick(id: string) {
    outs = null;
    const path = isSelf(d, selfId()) ? '/api/audio/output' : `/api/devices/${enc(d.id)}/audio/output`;
    try { await api(path, { method: 'PUT', body: { id } }); toast(`Output changed on ${nameOf(d)}`); } catch (e) { toast((e as Error).message, { error: true }); }
  }
</script>

<div class="mc" class:big class:on={playing} role="group" aria-roledescription="player"
  aria-label={`${title}${m.artist ? ` by ${m.artist}` : ''} on ${nameOf(d)}, ${playing ? 'playing' : 'paused'}`}>
  <span class="art">
    {#if art}<img src={art} alt="" draggable="false" />{:else}<Icon name="music" size={big ? 30 : 18} />{/if}
    {#if playing && !big}<span class="eq" aria-hidden="true"><i></i><i></i><i></i></span>{/if}
  </span>
  <div class="tx">
    <b>{title}</b>
    <small>{sub || nameOf(d)}</small>
  </div>
  <div class="ctl">
    <button type="button" class="ib press" disabled={!m.canPrev} onclick={() => media(d, 'previous')} aria-label="Previous"><Icon name="previous" size={big ? 20 : 17} /></button>
    <button type="button" class="pp press" onclick={() => media(d, 'play_pause')} aria-label={playing ? 'Pause' : 'Play'}><Icon name={playing ? 'pause' : 'play'} size={big ? 22 : 17} /></button>
    <button type="button" class="ib press" disabled={!m.canNext} onclick={() => media(d, 'next')} aria-label="Next"><Icon name="next" size={big ? 20 : 17} /></button>
  </div>
  {#if dur > 0}
    <div class="tl">
      <span>{fmtMs(pos)}</span>
      <!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_static_element_interactions, a11y_click_events_have_key_events -->
      <div class="bar" class:seek={!!m.canSeek} onclick={seekClick} onkeydown={seekKey} tabindex={m.canSeek ? 0 : -1}
        role={m.canSeek ? 'slider' : undefined} aria-label="Position" aria-valuemin={0} aria-valuemax={Math.round(dur / 1000)}
        aria-valuenow={Math.round(pos / 1000)} aria-valuetext={`${fmtMs(pos)} of ${fmtMs(dur)}`}>
        <i style:--p={Math.min(1, pos / dur)}></i>
      </div>
      <span>{fmtMs(dur)}</span>
    </div>
  {/if}
  {#if big || m.output}
    <button type="button" class="out press" bind:this={outBtn} onclick={output} aria-haspopup={d.source === 'report' ? undefined : 'menu'}
      title={d.source === 'report' ? 'Opens the output switcher on the phone' : 'Change output'}>
      <Icon name="speaker" size={13} /><span>{m.output || 'Output'}</span>
    </button>
  {/if}
</div>
{#if outs && outBtn}
  <Menu anchor={outBtn} onclose={() => (outs = null)} items={outs.map((o) => ({ label: o.name || o.id, icon: o.default ? 'check' : 'speaker', run: () => pick(o.id) }))} />
{/if}

<style>
  .mc { display: grid; grid-template-columns: auto 1fr auto; align-items: center; gap: 4px 12px; padding: 10px; border-radius: var(--r-card); background: var(--raised); }
  .art { position: relative; width: 44px; height: 44px; border-radius: 10px; background: var(--surface); display: grid; place-items: center; overflow: hidden; color: var(--muted); }
  .art img { width: 100%; height: 100%; object-fit: cover; }
  .tx { display: grid; min-width: 0; }
  .tx b, .tx small { white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .tx b { font-weight: 600; font-size: 14px; }
  .tx small { color: var(--muted); font-size: var(--fs-meta); }
  .ctl { display: flex; align-items: center; gap: 2px; }
  .pp { display: grid; place-items: center; width: 36px; height: 36px; border-radius: 50%; background: var(--accent); color: var(--accent-text); }
  .tl { grid-column: 1 / -1; display: grid; grid-template-columns: auto 1fr auto; align-items: center; gap: 10px; font-size: 11px; color: var(--muted); }
  .bar { position: relative; height: 16px; display: flex; align-items: center; border-radius: 4px; }
  .bar::before { content: ''; position: absolute; left: 0; right: 0; height: 4px; border-radius: 2px; background: var(--line); }
  .bar i { position: absolute; left: 0; right: 0; height: 4px; border-radius: 2px; background: var(--text); transform: scaleX(var(--p)); transform-origin: left; transition: transform 1s linear; }
  .bar.seek { cursor: pointer; }
  .bar.seek:hover::before, .bar.seek:hover i { height: 6px; }
  .out { grid-column: 1 / -1; justify-self: start; display: inline-flex; align-items: center; gap: 6px; font-size: 11px; color: var(--muted); padding: 3px 8px; border-radius: 999px; background: var(--surface); max-width: 100%; }
  .out span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .out:hover { color: var(--text); }
  .eq { position: absolute; inset: auto 0 0 0; height: 14px; display: flex; gap: 2px; align-items: flex-end; justify-content: center; padding-bottom: 3px; background: linear-gradient(transparent, #0008); }
  .eq i { width: 3px; height: 100%; background: #fff; border-radius: 1px; transform-origin: bottom; animation: eq .9s ease-in-out infinite alternate; }
  .eq i:nth-child(2) { animation-delay: -.3s; }
  .eq i:nth-child(3) { animation-delay: -.6s; }
  @keyframes eq { from { transform: scaleY(.25); } to { transform: scaleY(1); } }

  .big { grid-template-columns: 1fr; justify-items: center; text-align: center; padding: 18px; gap: 12px; background: transparent; }
  .big .art { width: min(220px, 60vw); height: auto; aspect-ratio: 1; border-radius: 22px; box-shadow: 0 24px 50px -20px #000; }
  .big .tx b { font-size: 18px; }
  .big .tx small { font-size: 13px; }
  .big .ctl { gap: 14px; }
  .big .pp { width: 56px; height: 56px; }
  .big .tl { width: 100%; }
  .big .out { justify-self: center; }
</style>
