<!-- SPDX-License-Identifier: GPL-3.0-or-later -->
<script lang="ts">
  // Two settings rows for one Quiet value (lib/quiet.ts): daily quiet hours, and a pause. Used for AI agents
  // (NotesSettings) and for phone notification pop-ups (Settings). The parent saves; this only builds the value.
  import { onDestroy } from 'svelte';
  import Icon from './Icon.svelte';
  import { hoursError, morningLabel, normQuiet, pauseHour, pauseMorning, paused, quietPut, untilLabel } from '../lib/quiet';
  import { toast } from '../lib/ui.svelte';
  import type { Quiet } from '../lib/types';

  let { quiet, save, what, hoursText, pauseText, hoursId, pauseId, disabled = false }: {
    quiet: Quiet | undefined;
    save: (q: Quiet, msg: string) => void;
    what: string; // what goes quiet, for labels and messages: "AI agents", "Phone notifications"
    hoursText: string; pauseText: string; // the rows' subtitles
    hoursId: string; pauseId: string; // the rows' element ids (settings search)
    disabled?: boolean;
  } = $props();

  const q = $derived(normQuiet(quiet));
  // the time fields: typed here, saved when both make sense
  let from = $state(''), to = $state('');
  $effect(() => { from = q.from; to = q.to; });

  // now moves when the pause ends, so "Paused until" goes away by itself
  let now = $state(Date.now()), timer: ReturnType<typeof setTimeout> | undefined;
  const isPaused = $derived(paused(q, now));
  $effect(() => {
    clearTimeout(timer);
    const left = q.until ? Date.parse(q.until) - Date.now() : 0;
    if (left > 0) timer = setTimeout(() => (now = Date.now()), Math.min(left + 500, 2 ** 31 - 1));
  });
  onDestroy(() => clearTimeout(timer));

  const put = (patch: Quiet, msg: string) => { now = Date.now(); save(quietPut({ ...q, ...patch }, now), msg); };
  function setTimes() {
    const err = hoursError(from, to);
    if (err) { toast(err, { error: true }); from = q.from; to = q.to; return; }
    if (from !== q.from || to !== q.to) put({ from, to }, `${what}: quiet from ${from} to ${to}`);
  }
  const pause = (until: string) => put({ until }, `${what} paused until ${untilLabel(until, Date.now())}`);
</script>

<div class="row qr" id={hoursId}><Icon name="moon" /><span class="grow">Quiet hours<small>{hoursText}</small></span>
  {#if q.hours}
    <span class="times">
      <input class="input time" type="time" bind:value={from} onchange={setTimes} {disabled} aria-label={`${what}: quiet hours from`} />
      <span aria-hidden="true">to</span>
      <input class="input time" type="time" bind:value={to} onchange={setTimes} {disabled} aria-label={`${what}: quiet hours to`} />
    </span>
  {/if}
  <button type="button" class="switch" role="switch" aria-checked={q.hours} aria-label={`${what}: quiet hours`} {disabled}
    onclick={() => put({ hours: !q.hours }, q.hours ? `${what}: quiet hours off` : `${what}: quiet from ${q.from} to ${q.to}`)}></button>
</div>
<div class="row qr" id={pauseId}><Icon name="pause" /><span class="grow">Pause<small aria-live="polite">{isPaused ? `Paused until ${untilLabel(q.until, now)}.` : pauseText}</small></span>
  <span class="acts">
    <button type="button" class="btn sm press" {disabled} onclick={() => pause(pauseHour(Date.now()))}>1 hour</button>
    <button type="button" class="btn sm press" {disabled} onclick={() => pause(pauseMorning(Date.now()))}>{morningLabel(now)}</button>
    {#if isPaused}<button type="button" class="btn sm primary press" {disabled} onclick={() => put({ until: undefined }, `${what}: pause over`)}>Resume</button>{/if}
  </span>
</div>

<style>
  .qr { flex-wrap: wrap; }
  .qr > .grow { flex: 1 1 220px; }
  .times, .acts { display: inline-flex; align-items: center; gap: 6px; flex-wrap: wrap; justify-content: flex-end; }
  .times { color: var(--muted); font-size: 13px; }
  .time { width: 108px; min-height: 34px; padding: 4px 8px; font-size: 13px; }
  .switch:disabled, .btn:disabled { opacity: .5; cursor: default; }
</style>
