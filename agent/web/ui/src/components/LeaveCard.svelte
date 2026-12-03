<!-- SPDX-License-Identifier: GPL-3.0-or-later -->
<script lang="ts">
  // Home's leave card (agent leave.go): while a plan is on, "Leaving in 24 min" (or "You are leaving") with the
  // checklist to tick (devices low on battery, the user's own items), +10 min and Cancel. Without a plan, nothing:
  // the palette ("leaving in 30"), the quick launcher and the Leaving shortcuts start one.
  import { onMount } from 'svelte';
  import { slide } from 'svelte/transition';
  import Icon from './Icon.svelte';
  import { extra, live } from '../lib/store.svelte';
  import { cancelLeave, leaveNow, loadLeave, lv, snoozeLeave, tickLeave } from '../lib/leave.svelte';
  import { reduced } from '../lib/ui.svelte';

  onMount(() => { loadLeave(); });
  const at = $derived(extra.tick - live.skew);
  const left = $derived(lv.plan ? Date.parse(lv.plan.at) - at : 0);
  const going = $derived(left <= 0);
  const mins = $derived(Math.max(0, Math.ceil(left / 60000)));
  const todo = $derived(lv.items.filter((i) => !i.done).length);
  let busy = $state(false);
  async function step(f: () => Promise<unknown>) { busy = true; try { await f(); } finally { busy = false; } }
</script>

{#if lv.plan}
  <section class="lc" class:go={going} transition:slide={{ duration: reduced() ? 0 : 180 }} aria-labelledby="lc-h">
    <header>
      <Icon name="map_pin" size={16} />
      <h2 id="lc-h">{going ? 'You are leaving' : `Leaving in ${mins} min`}{lv.plan.title !== 'Leaving' ? ` · ${lv.plan.title}` : ''}</h2>
      <span class="ct">{todo ? `${todo} to do` : 'All set'}</span>
    </header>
    {#if lv.items.length}
      <ul>
        {#each lv.items as it (it.id)}
          <li class:done={it.done}>
            <label>
              <input type="checkbox" checked={it.done} onchange={(e) => tickLeave(it.id, (e.currentTarget as HTMLInputElement).checked)} />
              <Icon name={it.kind === 'battery' ? 'battery_low' : 'check_square'} size={15} />
              <span>{it.text}</span>
            </label>
          </li>
        {/each}
      </ul>
    {/if}
    <div class="acts">
      {#if !going}<button type="button" class="btn sm primary press" disabled={busy} onclick={() => step(leaveNow)}>Leaving now</button>{/if}
      <button type="button" class="btn sm press" disabled={busy} onclick={() => step(() => snoozeLeave(10))}>+10 min</button>
      <button type="button" class="btn sm press" disabled={busy} onclick={() => step(cancelLeave)}>{going ? 'Done' : 'Cancel'}</button>
    </div>
  </section>
{/if}

<style>
  .lc { margin-bottom: 12px; padding: 12px 14px; border-radius: 14px; background: var(--surface); border: 1px solid color-mix(in srgb, var(--live) 30%, var(--line)); }
  .lc.go { border-color: var(--live); background: color-mix(in srgb, var(--live) 8%, var(--surface)); }
  header { display: flex; align-items: center; gap: 8px; color: var(--live); }
  h2 { margin: 0; font-size: 14px; font-weight: 600; color: var(--text); min-width: 0; overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
  .ct { margin-left: auto; font-size: var(--fs-meta); color: var(--muted); flex: none; }
  ul { list-style: none; margin: 10px 0 0; padding: 0; display: grid; gap: 2px; }
  label { display: flex; align-items: center; gap: 8px; padding: 6px 4px; border-radius: 8px; cursor: pointer; font-size: 13px; color: var(--text); }
  label:hover { background: var(--raised); }
  li.done span { color: var(--muted); text-decoration: line-through; }
  input { accent-color: var(--live); margin: 0; }
  .acts { display: flex; flex-wrap: wrap; gap: 6px; margin-top: 10px; }
</style>
