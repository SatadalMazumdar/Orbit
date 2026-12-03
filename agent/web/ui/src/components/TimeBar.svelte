<!-- SPDX-License-Identifier: GPL-3.0-or-later -->
<script lang="ts">
  // Home's time row (PROTOCOL 25): the first running or paused timer as a pill (title, live countdown, Pause/Resume,
  // Stop, "+N" more), else "Next up: Standup · 10:00" from the phone's calendar, and the Focus switch. Hidden on an
  // agent without timers. The countdown rolls forward on the store's 1 s tick (no polling).
  import { onMount } from 'svelte';
  import { fade } from 'svelte/transition';
  import Icon from './Icon.svelte';
  import { extra, live } from '../lib/store.svelte';
  import { activeTimer, fmtLeft, hm, msLeft, nextUp, timerTitle } from '../lib/timers';
  import { loadTimeState, stopTimer, tf, timerAct, toggleFocus } from '../lib/timers.svelte';
  import { reduced } from '../lib/ui.svelte';

  onMount(() => { loadTimeState(); });
  const at = $derived(extra.tick - live.skew);
  const act = $derived(activeTimer(tf.timers, at));
  const t = $derived(act.t);
  const next = $derived(t ? null : nextUp(tf.cal, at));
  let busy = $state(false);
  async function step(f: () => Promise<unknown>) { busy = true; try { await f(); } finally { busy = false; } }
</script>

{#if tf.ok}
  <div class="tb" transition:fade={{ duration: reduced() ? 0 : 160 }}>
    {#if t}
      <div class="pill" class:paused={t.state === 'paused'} role="group" aria-label="Timer">
        <Icon name={t.focus ? 'moon' : 'timer'} size={15} />
        <span class="ti">{timerTitle(t)}</span>
        <span class="cd" role="timer" aria-label={`${fmtLeft(msLeft(t, at))} left${t.state === 'paused' ? ', paused' : ''}`}>{fmtLeft(msLeft(t, at))}</span>
        {#if act.more}<span class="more" title={`${act.more} more timer${act.more > 1 ? 's' : ''}`}>+{act.more}</span>{/if}
        <button type="button" class="ib press" disabled={busy} aria-label={t.state === 'paused' ? 'Resume' : 'Pause'} title={t.state === 'paused' ? 'Resume' : 'Pause'}
          onclick={() => step(() => timerAct(t.id, t.state === 'paused' ? 'resume' : 'pause'))}><Icon name={t.state === 'paused' ? 'play' : 'pause'} size={14} /></button>
        <button type="button" class="ib press" disabled={busy} aria-label="Stop" title="Stop" onclick={() => step(() => stopTimer(t.id))}><Icon name="stop" size={14} /></button>
      </div>
    {:else if next}
      <p class="nx">Next up: <b>{next.title}</b> · {hm(next.start)}</p>
    {/if}
    <button type="button" class="btn sm ghost press fo" class:on={tf.focus.on} aria-pressed={tf.focus.on} disabled={tf.busy}
      title={tf.focus.on ? 'End the focus session on every device' : 'A 25 min Pomodoro with Do Not Disturb on your devices'} onclick={toggleFocus}>
      <Icon name="moon" size={14} />{tf.focus.on ? 'Focus on' : 'Focus'}
    </button>
  </div>
{/if}

<style>
  .tb { display: flex; align-items: center; gap: 8px; min-height: 32px; margin-bottom: 8px; }
  .pill {
    display: inline-flex; align-items: center; gap: 8px; min-width: 0; height: 32px; padding: 0 4px 0 12px; border-radius: 999px;
    background: var(--surface); border: 1px solid color-mix(in srgb, var(--live) 30%, var(--line)); color: var(--live); font-size: 13px;
  }
  .pill.paused { border-color: var(--line); color: var(--muted); }
  .ti { color: var(--text); font-weight: 500; min-width: 0; overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
  .cd { font-variant-numeric: tabular-nums; font-weight: 600; }
  .more { font-size: 11px; font-weight: 600; padding: 1px 6px; border-radius: 999px; background: var(--raised); color: var(--muted); }
  .ib { display: grid; place-items: center; width: 26px; height: 26px; border-radius: 999px; color: var(--muted); flex: none; }
  .ib:hover:not(:disabled) { background: var(--raised); color: var(--text); }
  .nx { min-width: 0; font-size: var(--fs-meta); color: var(--muted); overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
  .nx b { color: var(--text); font-weight: 500; }
  .fo { margin-left: auto; color: var(--muted); flex: none; }
  .fo.on { color: var(--live); background: color-mix(in srgb, var(--live) 14%, transparent); }
</style>
