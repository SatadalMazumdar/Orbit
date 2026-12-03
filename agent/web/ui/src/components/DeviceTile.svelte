<!-- SPDX-License-Identifier: GPL-3.0-or-later -->
<script lang="ts">
  // One device on Home: ring, name, one meta line and its one primary action. Click the tile → device view
  // (shared-element transition). Files dropped on a phone/PC tile are sent to it. Accessories are small tiles.
  import Icon from './Icon.svelte';
  import OrbitRing from './OrbitRing.svelte';
  import { ringOf } from '../lib/ring';
  import { batteryState, own } from '../lib/core';
  import { ACT, FIND_HUB_URL, actLabel, canSend, hostLabel, isAcc, isFindHub, isSelf, kindIcon, leftBehind, metaLine, nameOf, pendingText, primaryOf, spotMap } from '../lib/devices';
  import { host as thisHost } from '../lib/session.svelte';
  import { byId, extra, now, openUrl, ringOfAction, run, media, selfId, sendDropTo } from '../lib/store.svelte';
  import { openDevice } from '../lib/ui.svelte';
  import type { Device } from '../lib/types';

  let { d, index = 0 }: { d: Device; index?: number } = $props();

  const self = $derived(isSelf(d, selfId()));
  const acc = $derived(isAcc(d));
  const fh = $derived(isFindHub(d)); // a Find Hub tag: static ring, "Find" opens Find Hub on the web
  const ring = $derived(ringOf(d));
  const rs = $derived(ringOfAction(d.id));
  const bat = $derived(batteryState(d.battery));
  const pend = $derived(d.online ? pendingText(d, now()) : '');
  const host = $derived(acc ? byId(d.parentId || '') : undefined);
  const lost = $derived(acc ? leftBehind(d, now(), host) : null);
  const spot = $derived(acc ? spotMap(d) : ''); // where it dropped: a left-behind alert (phones) or just a map (PCs)
  const base = $derived(pend || lost?.text || metaLine(d, now(), hostLabel(host, selfId(), thisHost.here)));
  // accessories are narrow: the battery joins the meta line instead of the corner
  const meta = $derived(acc && bat && !lost ? `${bat.lv}%${ring.charging ? ' · charging' : ''} · ${base}` : base);
  const primary = $derived(primaryOf(d, selfId()));
  const ringing = $derived(!!own(extra.ringing, d.id));
  const shown = $derived(primary === 'ring' && ringing ? 'ring_stop' : primary);
  const playing = $derived(d.media?.state === 'playing');
  const pLabel = $derived(shown === 'play_pause' ? (playing ? 'Pause' : 'Play') : shown === 'ring_stop' ? 'Stop' : actLabel(d, shown));
  const pIcon = $derived(shown === 'play_pause' ? (playing ? 'pause' : 'play') : ACT[shown]?.[1] || 'other');
  const busy = $derived(rs === 'busy');

  function primaryTap(ev: MouseEvent) {
    ev.stopPropagation();
    if (shown === 'play_pause') return media(d, 'play_pause'); // the media session, on PCs and phones alike
    if (shown === 'find') return openUrl(FIND_HUB_URL); // Orbit can't ring these; Google's Find Hub can
    run(d, shown);
  }

  let drop = $state(false);
  const sendable = $derived(canSend(d, selfId()));
  const hasFiles = (e: DragEvent) => [...(e.dataTransfer?.types || [])].includes('Files');
  function over(e: DragEvent) {
    if (!sendable || !hasFiles(e)) return;
    e.preventDefault();
    e.dataTransfer!.dropEffect = 'copy';
    drop = true;
  }
  function dropped(e: DragEvent) {
    drop = false;
    if (!sendable || !hasFiles(e)) return;
    e.preventDefault();
    sendDropTo(d, e.dataTransfer ?? null); // files and folders (PROTOCOL 43)
  }
</script>

<article class="tile" class:acc class:off={!ring.online && !fh} class:drop data-card data-id={d.id} style:--i={index}
  ondragover={over} ondragleave={() => (drop = false)} ondrop={dropped}>
  <button type="button" class="open press" onclick={() => openDevice(d.id)}
    aria-label={`${nameOf(d)}${self ? `, ${thisHost.here}` : ''}, ${ring.label}${meta ? `, ${meta}` : ''}. Open controls`}>
    <OrbitRing {ring} icon={kindIcon(d)} size={acc ? 34 : 52} state={rs} key={d.id} />
    <span class="txt">
      <span class="nm"><span class="name">{nameOf(d)}</span>{#if self}<span class="badge">{thisHost.here}</span>{/if}</span>
      <span class="meta" class:warn={!!pend || !!lost}>{#if pend}<Icon name="timer" size={12} />{/if}{meta}</span>
    </span>
    {#if bat && !acc}
      <span class="lv tone-{ring.tone}">{#if ring.charging}<Icon name="wake" size={11} stroke={2.4} />{/if}{bat.lv}%</span>
    {/if}
  </button>
  {#if spot}
    <button type="button" class="ib sm press" class:lost={!!lost} onclick={() => openUrl(spot)} title="Show where it was last connected" aria-label={`Show where ${nameOf(d)} was last connected on a map`}>
      <Icon name="map_pin" size={15} />
    </button>
  {/if}
  {#if shown && !acc}
    <button type="button" class="act press" class:wake={shown === 'wake'} class:on={shown === 'ring_stop'} aria-busy={busy}
      disabled={busy && shown !== 'ring_stop'} onclick={primaryTap} aria-label={`${pLabel} ${nameOf(d)}`}>
      <Icon name={pIcon} size={15} />{pLabel}
    </button>
  {:else if shown && acc}
    <button type="button" class="ib sm press" class:on={ringing} onclick={primaryTap} aria-label={`${pLabel} ${nameOf(d)}`} title={fh ? 'Open Find Hub' : pLabel}>
      <Icon name={fh ? 'radar' : ringing ? 'stop' : 'bell'} size={15} />
    </button>
  {/if}
  {#if drop}<span class="dropl"><Icon name="upload" size={16} />Drop to send</span>{/if}
</article>

<style>
  .tile {
    position: relative; display: flex; flex-direction: column; gap: 10px; padding: 12px; min-width: 0; height: 100%;
    background: var(--surface); border-radius: var(--r-tile); border: 1px solid transparent;
    transition: background-color var(--dur-snappy) ease-out, border-color var(--dur-snappy) ease-out, opacity var(--dur-smooth) ease-out;
  }
  .tile:hover { background: color-mix(in srgb, var(--surface) 60%, var(--raised)); }
  .tile.drop { border-color: var(--live); background: color-mix(in srgb, var(--live) 8%, var(--surface)); }
  .open { display: flex; flex-direction: column; align-items: flex-start; gap: 10px; width: 100%; min-width: 0; border-radius: 14px; position: relative; }
  .txt { display: grid; gap: 1px; min-width: 0; width: 100%; }
  .nm { display: flex; align-items: center; gap: 6px; min-width: 0; }
  .name { font-size: var(--fs-label); font-weight: 600; letter-spacing: -.01em; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .badge { font-size: 10px; font-weight: 600; text-transform: uppercase; letter-spacing: .04em; color: var(--muted); background: var(--raised); padding: 1px 6px; border-radius: 999px; flex: none; }
  .meta { display: flex; align-items: center; gap: 4px; color: var(--muted); font-size: var(--fs-meta); overflow: hidden; white-space: nowrap; text-overflow: ellipsis; min-width: 0; }
  .meta.warn { color: var(--warn); }
  .lv { position: absolute; top: 2px; right: 0; display: inline-flex; align-items: center; gap: 2px; font-size: var(--fs-meta); font-weight: 500; color: var(--muted); }
  .lv.tone-live { color: var(--live); }
  .lv.tone-warn { color: var(--warn); }
  .lv.tone-bad { color: var(--bad); }
  .off .name { color: var(--muted); }
  .act {
    display: inline-flex; align-items: center; justify-content: center; gap: 7px; height: 36px; border-radius: 12px;
    background: var(--raised); font-weight: 500; font-size: 13px; margin-top: auto;
  }
  .act:hover:not(:disabled) { background: var(--raised-hover); }
  .act.wake { background: color-mix(in srgb, var(--live) 16%, var(--raised)); color: var(--live); }
  .act.on { background: var(--accent); color: var(--accent-text); }
  .act[aria-busy='true'] { opacity: .6; }

  /* accessories: one compact row after their host */
  .tile.acc { flex-direction: row; align-items: center; padding: 8px 6px 8px 10px; gap: 4px; border-radius: 16px; }
  .tile.acc .open { flex-direction: row; align-items: center; gap: 10px; flex: 1; width: auto; min-width: 0; }
  .tile.acc .name { font-size: 13px; font-weight: 500; }
  .lost { color: var(--warn); }

  .dropl {
    position: absolute; inset: 0; display: grid; place-content: center; grid-auto-flow: column; gap: 6px; align-items: center;
    border-radius: inherit; background: color-mix(in srgb, var(--bg) 70%, transparent); color: var(--live); font-weight: 500; pointer-events: none;
  }
</style>
