<!-- SPDX-License-Identifier: GPL-3.0-or-later -->
<script lang="ts">
  // Settings → Leaving (agent leave.go): plan from the phones' calendars (which words mean leaving, how early), the
  // battery level that asks to charge a device, and the user's own checklist. "I'm leaving now / in 30" also run from
  // the palette, the quick launcher (works over any app) and Home's or the island's shortcuts.
  import { onMount } from 'svelte';
  import Icon from './Icon.svelte';
  import { loadLeave, lv, putLeavePrefs, startLeave, type LeavePrefs } from '../lib/leave.svelte';

  onMount(() => { loadLeave(); });
  let draft = $state<LeavePrefs | null>(null), busy = $state(false), newItem = $state(''), kw = $state('');
  $effect(() => { if (lv.prefs && !draft) { draft = structuredClone($state.snapshot(lv.prefs)); kw = draft.keywords.join(', '); } });

  async function save(patch: Partial<LeavePrefs> = {}) {
    if (!draft) return;
    Object.assign(draft, patch);
    busy = true;
    const p: LeavePrefs = { ...$state.snapshot(draft), keywords: kw.split(',').map((k) => k.trim()).filter(Boolean) };
    if (await putLeavePrefs(p) && lv.prefs) { draft = structuredClone($state.snapshot(lv.prefs)); kw = draft.keywords.join(', '); }
    busy = false;
  }
  function addItem() {
    const t = newItem.trim();
    if (!draft || !t) return;
    newItem = '';
    save({ checklist: [...draft.checklist, t] });
  }
</script>

{#if !draft}
  <p class="hint">Loading…</p>
{:else}
  <p class="hint lead">Tell Orbit you’re leaving, and it lists what to do first: devices to charge and your own checklist. When it’s time, every device reminds you.</p>
  <div class="group">
    <div class="row" id="s-leave-try"><Icon name="map_pin" /><span class="grow">Try it<small>Or type “leaving in 15” in quick search, from any app.</small></span>
      <button type="button" class="btn sm press" onclick={() => startLeave(0)}>Leaving now</button>
      <button type="button" class="btn sm press" onclick={() => startLeave(30)}>In 30 min</button>
    </div>
  </div>

  <h3 class="label" id="s-leave-list">Checklist</h3>
  <div class="group">
    <div class="row"><Icon name="battery_low" /><span class="grow">Remind me to charge below<small>Phones, laptops and earbuds that aren’t charging.</small></span>
      <select class="input sel" aria-label="Battery level" value={draft.battery} disabled={busy} onchange={(e) => save({ battery: Number((e.currentTarget as HTMLSelectElement).value) })}>
        {#each [20, 30, 40, 50, 60, 70, 80, 90, 100] as v (v)}<option value={v}>{v}%</option>{/each}
      </select>
    </div>
    {#each draft.checklist as t, i (i + t)}
      <div class="row"><Icon name="check_square" /><span class="grow">{t}</span>
        <button type="button" class="ib press" aria-label={`Remove ${t}`} title="Remove" disabled={busy} onclick={() => save({ checklist: draft!.checklist.filter((_, j) => j !== i) })}><Icon name="close" size={14} /></button>
      </div>
    {/each}
    <form class="row" onsubmit={(e) => { e.preventDefault(); addItem(); }}>
      <Icon name="plus" />
      <input class="input grow"  placeholder="Add an item, like passport or water bottle" maxlength="80" bind:value={newItem} aria-label="New checklist item" />
      <button type="submit" class="btn sm press" disabled={busy || !newItem.trim()}>Add</button>
    </form>
  </div>

  <h3 class="label" id="s-leave-cal">From your calendar</h3>
  <div class="group">
    <div class="row"><Icon name="calendar" /><span class="grow">Plan from calendar events<small>Uses events on your phone’s calendar with one of the words below in the title.</small></span>
      <button type="button" class="switch" role="switch" aria-checked={!draft.off} aria-label="Plan from calendar events" disabled={busy} onclick={() => save({ off: !draft!.off })}></button>
    </div>
    {#if !draft.off}
      <div class="row"><Icon name="clock" /><span class="grow">Start the checklist</span>
        <select class="input sel" aria-label="How early" value={draft.lead} disabled={busy} onchange={(e) => save({ lead: Number((e.currentTarget as HTMLSelectElement).value) })}>
          {#each [10, 15, 20, 30, 45, 60, 90, 120] as v (v)}<option value={v}>{v} min before</option>{/each}
        </select>
      </div>
      <div class="row col"><span class="grow">Words that mean leaving<small>Whole words, separated by commas: trip, flight, leave…</small></span>
        <input class="input kw" bind:value={kw} aria-label="Words that mean leaving" onchange={() => save()} />
      </div>
    {/if}
  </div>
{/if}

<style>
  .sel { width: auto; min-height: 32px; padding: 4px 8px; font-size: 13px; }
  .row.col { flex-wrap: wrap; }
  .kw { flex: 1 1 100%; min-height: 34px; padding: 6px 10px; font-size: 13px; }
  form.row .input { min-height: 32px; padding: 4px 10px; font-size: 13px; }
</style>
