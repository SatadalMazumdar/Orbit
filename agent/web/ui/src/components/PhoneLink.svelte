<!-- SPDX-License-Identifier: GPL-3.0-or-later -->
<script lang="ts">
  // Phone ↔ PC media on a paired phone's view (docs/PROTOCOL.md 29.3): start / stop each link from this PC — the
  // phone's mic as this PC's virtual cable, this PC's audio on the phone (+ Low data), the phone's audio here, and
  // the phone's camera in a viewer (sheet "camera"). Polls GET /api/devices/{id}/link (quick while the phone is
  // being asked); the state per kind is lib/medialink.ts linkStep. Hidden for phones this PC isn't paired with (404).
  import { slide } from 'svelte/transition';
  import Icon from './Icon.svelte';
  import { api, enc, post, type ApiError } from '../lib/api';
  import { nameOf } from '../lib/devices';
  import {
    CABLE_URL, LINK_KINDS, LINK_OFF, active, busy, linkBody, linkStateOf, linkStep, linkText, pollEvery, unavailable, waitText,
    type LinkEv, type LinkKind, type LinkState, type LinkUi,
  } from '../lib/medialink';
  import { pref, setPref } from '../lib/prefs';
  import { host } from '../lib/session.svelte';
  import { byId, openUrl, selfId } from '../lib/store.svelte';
  import { openSheet, reduced, ui } from '../lib/ui.svelte';
  import type { Device } from '../lib/types';

  let { d }: { d: Device } = $props();
  const id = $derived(d.id);
  const name = $derived(nameOf(d) || 'the phone');
  const pcName = $derived(nameOf(byId(selfId())) || host.here);
  const ms = (n: number) => (reduced() ? 0 : n);

  let st = $state<LinkState | null>(null), gone = $state(false);
  let ls = $state<Record<LinkKind, LinkUi>>({ mic: LINK_OFF, listen: LINK_OFF, speakers: LINK_OFF, camera: LINK_OFF });
  let low = $state(!!pref('linkLow', false));
  const step = (k: LinkKind, ev: LinkEv) => { ls[k] = linkStep(ls[k], ev); };

  // ---- polling ----
  let timer = 0, alive = false;
  async function poll(devId: string) {
    try {
      const r = linkStateOf(await api(`/api/devices/${enc(devId)}/link`, { timeout: 8000 }));
      if (!alive || devId !== id) return;
      st = r; gone = false;
      for (const k of LINK_KINDS) step(k, { t: 'server', info: r.links[k], phone: name, kind: k });
    } catch (e) {
      if (alive && devId === id && (e as ApiError).status === 404) gone = true; // not a paired phone, or an older agent
    }
  }
  function schedule(after: number) {
    clearTimeout(timer);
    const devId = id;
    timer = window.setTimeout(async () => {
      await poll(devId);
      if (alive && devId === id) schedule(pollEvery(Object.values(ls)));
    }, after);
  }
  $effect(() => {
    void id;
    alive = true; st = null; gone = false;
    ls = { mic: LINK_OFF, listen: LINK_OFF, speakers: LINK_OFF, camera: LINK_OFF };
    schedule(0);
    return () => { alive = false; clearTimeout(timer); };
  });

  // ---- actions ----
  async function start(k: LinkKind) {
    if (k === 'camera') { openSheet('camera', id); return; } // the viewer starts it and stops it when closed
    step(k, { t: 'start' });
    try {
      await post(`/api/devices/${enc(id)}/link`, linkBody(k, 'start', { low }), { timeout: 15000 });
      step(k, { t: 'started' });
    } catch (e) { step(k, { t: 'failed', error: (e as Error).message }); }
    schedule(1500);
  }
  async function stop(k: LinkKind) {
    step(k, { t: 'stop' });
    try { await api(`/api/devices/${enc(id)}/link/${k}`, { method: 'DELETE' }); step(k, { t: 'stopped' }); }
    catch (e) { step(k, { t: 'failed', error: (e as Error).message }); }
    schedule(1500);
  }
  function setLow(v: boolean) { low = v; setPref('linkLow', v); }
  const since = (s?: string) => {
    const t = s ? Date.parse(s) : NaN;
    return Number.isFinite(t) ? ` · since ${new Date(t).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })}` : '';
  };
  const camOpen = $derived(ui.sheet === 'camera' && ui.sheetArg === id);
</script>

{#if st && !gone}
  <div class="pl" aria-labelledby={`pl-h-${id}`}>
    <h3 class="label" id={`pl-h-${id}`}>Audio &amp; camera</h3>
    <div class="group">
      {#each LINK_KINDS as k (k)}
        {@const s = ls[k]}
        {@const t = linkText(k, name, host.here)}
        {@const why = unavailable(k, st, pcName)}
        <div class="row" class:on={s.phase === 'on'} class:wait={s.phase === 'waiting' || s.phase === 'starting'} class:err={s.phase === 'error'}>
          <span class="ic"><Icon name={t.icon} /></span>
          <span class="grow">{t.label}
            <small aria-live="polite">
              {#if s.phase === 'on'}<span class="ok">{t.on}{k === 'listen' && s.low ? ' · Low data' : ''}{since(s.since)}</span>
              {:else if s.phase === 'waiting' || s.phase === 'starting'}{waitText(k, name)}
              {:else if s.phase === 'stopping'}Stopping…
              {:else if s.phase === 'error'}<span class="bad" role="alert">{s.error}</span>
              {:else if why}{why}{#if k === 'mic'} · <button type="button" class="lnk" onclick={() => openUrl(CABLE_URL)}>Get VB-CABLE</button>{/if}
              {:else}{t.sub}{/if}
            </small>
          </span>
          {#if busy(s) || s.phase === 'waiting'}
            {#if s.phase !== 'stopping'}<span class="spin" aria-hidden="true"></span>{/if}
            {#if k === 'camera' && !camOpen && s.phase === 'waiting'}<button type="button" class="btn sm press" onclick={() => openSheet('camera', id)}>Show</button>{/if}
            <button type="button" class="btn sm ghost press" disabled={busy(s)} onclick={() => stop(k)}>Cancel</button>
          {:else if s.phase === 'on'}
            {#if k === 'camera'}<button type="button" class="btn sm press" onclick={() => openSheet('camera', id)}><Icon name="camera" size={14} />Show</button>{/if}
            <button type="button" class="btn sm press" onclick={() => stop(k)}><Icon name="stop" size={14} />Stop</button>
          {:else}
            {#if s.phase === 'error'}<button type="button" class="ib sm press" aria-label="Dismiss" title="Dismiss" onclick={() => step(k, { t: 'dismiss' })}><Icon name="close" size={14} /></button>{/if}
            <button type="button" class="btn sm press" disabled={!!why} title={why || undefined} onclick={() => start(k)}>
              <Icon name={k === 'camera' ? 'camera' : 'play'} size={14} />{s.phase === 'error' ? 'Try again' : k === 'camera' ? 'Open' : 'Start'}</button>
          {/if}
        </div>
        {#if k === 'listen' && !why}
          <div class="row sub" transition:slide={{ duration: ms(160) }}>
            <span class="grow">Low data<small>Mono at half the data, for Bluetooth or mobile data{active(ls.listen) ? ' · used the next time it starts' : ''}</small></span>
            <button type="button" class="switch" role="switch" aria-checked={low} aria-label="Low data" onclick={() => setLow(!low)}></button>
          </div>
        {/if}
      {/each}
    </div>
  </div>
{/if}

<style>
  .pl { display: grid; gap: 6px; }
  .pl > .label { padding: 4px 4px 0; }
  .ic { display: grid; place-items: center; color: var(--muted); }
  .row.on .ic { color: var(--live); }
  .row.wait .ic { color: var(--warn); }
  .row.err .ic { color: var(--danger); }
  .ok { color: var(--live); }
  .bad { color: var(--danger); }
  .row .spin { color: var(--muted); }
  .row.sub { min-height: 44px; padding-top: 6px; padding-bottom: 8px; padding-left: 44px; border-top: none; }
  .lnk { padding: 0; background: none; color: inherit; font: inherit; text-decoration: underline; }
  .lnk:hover { color: var(--text); }
</style>
