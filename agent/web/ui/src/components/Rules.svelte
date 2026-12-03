<!-- SPDX-License-Identifier: GPL-3.0-or-later -->
<script lang="ts">
  // Smart triggers (PROTOCOL 26): rules this PC runs by itself — when a phone leaves or comes home, when you sit
  // down here, when a battery crosses a level, when an accessory connects, at a time. Saved with PUT /api/rules on
  // this PC only; each PC has its own. Ready-made templates add one in a tap, then they are editable.
  import { onMount } from 'svelte';
  import { slide } from 'svelte/transition';
  import Icon from './Icon.svelte';
  import Sheet from './Sheet.svelte';
  import { api } from '../lib/api';
  import { DELAYABLE, actLabel, isAcc, isPhone, nameOf } from '../lib/devices';
  import { DELAYS } from '../lib/scenes';
  import { ACC_KINDS, ACTIONS, ALL_PCS, DAYS, MAX_RULES, TRIGGERS, cleanRule, describeTrigger, newRule, ruleActs, ruleDevices,
    ruleProblem, summary, templates, trigIcon, type Rule, type RuleAction, type RuleRun, type TriggerType } from '../lib/rules';
  import { host } from '../lib/session.svelte';
  import { devices, selfId } from '../lib/store.svelte';
  import type { Scene } from '../lib/types';
  import { reduced, toast } from '../lib/ui.svelte';

  let list = $state<Rule[] | null>(null), runs = $state<RuleRun[]>([]), draft = $state<Rule | null>(null), busy = $state(false), err = $state('');
  const ms = (n: number) => (reduced() ? 0 : n);
  const devs = $derived(devices());
  // A rule runs this PC's own multi-step shortcuts only: one made on another PC can't be started from a rule here.
  let scenes = $state<Scene[]>([]);
  const targets = $derived(ruleDevices(devs, selfId()));
  const phones = $derived(devs.filter((d) => isPhone(d) && d.source === 'report'));
  const accs = $derived(devs.filter((d) => isAcc(d)));
  const batt = $derived(devs.filter((d) => !!d.battery));
  const tpls = $derived(templates(devs, selfId(), scenes));
  const full = $derived(!!list && list.length >= MAX_RULES);

  async function loadRuns() { try { runs = (await api('/api/rules/log')).runs || []; } catch { /* keep the last list */ } }
  onMount(() => {
    api('/api/rules').then((r) => (list = r.rules || [])).catch((e) => { err = (e as Error).message; list = []; });
    api('/api/scenes?local=1').then((r) => (scenes = r.scenes || [])).catch(() => { /* none to offer */ });
    loadRuns();
    const t = setInterval(loadRuns, 15000);
    return () => clearInterval(t);
  });

  async function saveAll(next: Rule[], msg: string): Promise<Rule[] | null> {
    busy = true;
    try {
      const r = await api('/api/rules', { method: 'PUT', body: { rules: next.map(cleanRule) } });
      list = r.rules || [];
      toast(msg);
      return list;
    } catch (e) { toast((e as Error).message, { error: true }); return null; }
    finally { busy = false; }
  }
  const toggle = (r: Rule) => list && saveAll(list.map((x) => (x.id === r.id ? { ...x, enabled: !x.enabled } : x)), r.enabled ? `${r.name} off` : `${r.name} on`);
  async function addTemplate(make: () => Rule[]) {
    if (!list) return;
    const add = make();
    if (list.length + add.length > MAX_RULES) return toast(`At most ${MAX_RULES} triggers`, { error: true });
    const saved = await saveAll([...list, ...add], add.length > 1 ? `${add.length} triggers added` : `${add[0].name} added`);
    if (saved) edit(saved[saved.length - add.length]);
  }
  function edit(r: Rule | null) { draft = JSON.parse(JSON.stringify(r || newRule())); }
  async function save(remove = false) {
    if (!draft || !list) return;
    const p = remove ? '' : ruleProblem(draft);
    if (p) return toast(p, { error: true });
    const d = draft;
    const next = remove ? list.filter((x) => x.id !== d.id) : d.id ? list.map((x) => (x.id === d.id ? d : x)) : [...list, d];
    if (await saveAll(next, remove ? 'Trigger deleted' : 'Trigger saved')) draft = null;
  }

  function setTrigger(type: TriggerType) {
    if (!draft) return;
    const t = draft.trigger;
    draft.trigger = { type, ...(type === 'battery_below' ? { percent: 20 } : type === 'battery_full' ? { percent: 100 } : type === 'active_on' ? { idleMin: 5 }
      : type === 'time' ? { at: t.at || '23:30', days: [], windowMin: 0 } : {}) };
  }
  function addAction(type: RuleAction['type']) {
    if (!draft) return;
    const a: RuleAction = { type };
    if (type === 'device') { a.deviceId = ALL_PCS; a.action = 'lock'; }
    if (type === 'scene') a.sceneId = scenes[0]?.id || '';
    if (type === 'island_alert') a.text = '';
    if (type === 'pause_media') a.target = 'this';
    if (type === 'left_behind_alerts') a.on = true;
    draft.actions.push(a);
  }
  function setDev(a: RuleAction, id: string) {
    a.deviceId = id;
    const al = ruleActs(id, devs);
    if (!al.includes(a.action || '')) a.action = al[0] || '';
  }
  const toggleDay = (d: number) => { if (!draft) return; const s = new Set(draft.trigger.days || []); if (s.has(d)) s.delete(d); else s.add(d); draft.trigger.days = [...s].sort(); };
  const when = (iso: string) => { const t = new Date(iso); return isNaN(+t) ? '' : t.toLocaleString([], { weekday: 'short', hour: '2-digit', minute: '2-digit' }); };
</script>

<Sheet title="Smart triggers">
  <div class="ru">
    <p class="hint">{host.Here} runs these by itself: when a trigger happens and its conditions hold, the actions run once. Each PC keeps its own triggers — “When I sit at this PC” belongs on the laptop you sit at.</p>
    {#if err}<p class="err" role="alert">{err}</p>{/if}
    {#if !list}<div class="group"><div class="row"><span class="spin"></span></div></div>
    {:else if list.length}
      <ul class="group lst">
        {#each list as r (r.id)}
          <li class="row">
            <Icon name={trigIcon(r.trigger.type)} />
            <span class="grow">{r.name}<small>{summary(r, devs, scenes)}</small></span>
            <button type="button" class="ib sm press" onclick={() => edit(r)} aria-label={`Edit ${r.name}`}><Icon name="edit" size={15} /></button>
            <button type="button" class="switch" role="switch" aria-checked={r.enabled} aria-label={r.name} disabled={busy} onclick={() => toggle(r)}></button>
          </li>
        {/each}
      </ul>
    {/if}

    <h3 class="label">Add{#if full}<span class="full"> · {MAX_RULES} is the most; delete one first</span>{/if}</h3>
    <div class="add">
      {#each tpls as t (t.id)}
        <button type="button" class="tg press" title={t.hint} disabled={!list || full || busy} onclick={() => addTemplate(t.make)}>
          <Icon name={t.icon} size={16} /><span>{t.label}<small>{t.hint}</small></span><Icon name="plus" size={14} />
        </button>
      {/each}
    </div>
    <button type="button" class="btn sm press new" disabled={!list || full} onclick={() => edit(null)}><Icon name="plus" size={14} />New trigger…</button>

    {#if draft}
      <form class="group ed" onsubmit={(e) => { e.preventDefault(); save(); }} transition:slide={{ duration: ms(220) }}>
        <div class="row"><input class="input" bind:value={draft.name} maxlength="64" placeholder="Name, e.g. When I leave home" aria-label="Trigger name" /></div>
        <div class="row">
          <span class="lbl">When</span>
          <select class="input" value={draft.trigger.type} onchange={(e) => setTrigger(e.currentTarget.value as TriggerType)} aria-label="Trigger">
            {#each TRIGGERS as [k, l] (k)}<option value={k}>{l}</option>{/each}
          </select>
          {#if draft.trigger.type === 'leave_home' || draft.trigger.type === 'arrive_home'}
            <select class="input" bind:value={draft.trigger.device} aria-label="Phone">
              <option value={undefined}>Any of my phones</option>
              {#each phones as d (d.id)}<option value={d.id}>{nameOf(d)}</option>{/each}
            </select>
          {:else if draft.trigger.type === 'active_on'}
            <label class="inl">after <input class="input num" type="number" min="1" max="240" bind:value={draft.trigger.idleMin} aria-label="Minutes away" /> min away</label>
          {:else if draft.trigger.type === 'battery_below' || draft.trigger.type === 'battery_full'}
            <select class="input" bind:value={draft.trigger.device} aria-label="Device">
              <option value={undefined}>Any device or accessory</option>
              {#each batt as d (d.id)}<option value={d.id}>{nameOf(d)}</option>{/each}
            </select>
            <label class="inl">{draft.trigger.type === 'battery_below' ? 'below' : 'at'} <input class="input num" type="number" min={draft.trigger.type === 'battery_below' ? 5 : 50} max={draft.trigger.type === 'battery_below' ? 95 : 100} bind:value={draft.trigger.percent} aria-label="Percent" /> %</label>
          {:else if draft.trigger.type === 'accessory_connected' || draft.trigger.type === 'accessory_disconnected'}
            <select class="input" bind:value={draft.trigger.kind} aria-label="Kind">
              {#each ACC_KINDS as [k, l] (k)}<option value={k || undefined}>{l}</option>{/each}
            </select>
            {#if accs.length}
              <select class="input" bind:value={draft.trigger.device} aria-label="Accessory">
                <option value={undefined}>Any one</option>
                {#each accs as d (d.id)}<option value={d.id}>{nameOf(d)}</option>{/each}
              </select>
            {/if}
          {:else if draft.trigger.type === 'time'}
            <input class="input time" type="time" bind:value={draft.trigger.at} aria-label="Time" />
          {/if}
        </div>
        {#if draft.trigger.type === 'time'}
          <div class="row days" role="group" aria-label="Days">
            {#each DAYS as l, d (d)}
              <button type="button" class="chip press" aria-pressed={!!draft.trigger.days?.includes(d)} onclick={() => toggleDay(d)}>{l}</button>
            {/each}
            <small>{draft.trigger.days?.length ? '' : 'Every day'}</small>
          </div>
          <div class="row"><label class="inl">Keep waiting for the conditions <input class="input num" type="number" min="0" max="720" bind:value={draft.trigger.windowMin} aria-label="Window in minutes" /> min</label></div>
        {/if}
        <p class="hint sub">{describeTrigger(draft.trigger, devs)}</p>

        <span class="lbl">Only if</span>
        {#each draft.conditions as c, j (j)}
          <div class="row step">
            {#if c.type === 'pc_idle'}
              <label class="inl grow">{host.Here} has been idle for <input class="input num" type="number" min="1" max="1440" bind:value={c.min} aria-label="Idle minutes" /> min</label>
            {:else}
              <label class="inl grow">Between <input class="input time" type="time" bind:value={c.from} aria-label="From" /> and <input class="input time" type="time" bind:value={c.to} aria-label="To" /></label>
            {/if}
            <button type="button" class="ib sm press" onclick={() => draft!.conditions.splice(j, 1)} aria-label="Remove condition"><Icon name="close" size={14} /></button>
          </div>
        {/each}
        <div class="row foot">
          <button type="button" class="btn sm press" onclick={() => draft!.conditions.push({ type: 'pc_idle', min: 15 })}><Icon name="plus" size={14} />{host.Here} is idle</button>
          <button type="button" class="btn sm press" onclick={() => draft!.conditions.push({ type: 'between', from: '22:00', to: '07:00' })}><Icon name="plus" size={14} />Time of day</button>
        </div>

        <span class="lbl">Then</span>
        {#each draft.actions as a, j (j)}
          <div class="row step">
            <span class="n">{j + 1}</span>
            {#if a.type === 'device'}
              <select class="input" value={a.deviceId} onchange={(e) => setDev(a, e.currentTarget.value)} aria-label="Device">
                <option value={ALL_PCS}>Every PC</option>
                {#if a.deviceId && a.deviceId !== ALL_PCS && !targets.some((d) => d.id === a.deviceId)}<option value={a.deviceId}>Unknown device</option>{/if}
                {#each targets as d (d.id)}<option value={d.id}>{nameOf(d)}</option>{/each}
              </select>
              <select class="input" bind:value={a.action} aria-label="Action">
                {#each ruleActs(a.deviceId || '', devs) as x (x)}<option value={x}>{actLabel(devs.find((d) => d.id === a.deviceId) || { id: '' }, x)}</option>{/each}
              </select>
              {#if a.action === 'volume_set'}
                <input class="input num" type="number" min="0" max="100" bind:value={a.value} aria-label="Volume (0–100)" />
              {:else if DELAYABLE.has(a.action || '')}
                <select class="input" value={a.delaySec || 0} onchange={(e) => (a.delaySec = Number(e.currentTarget.value))} aria-label="When">
                  {#each [...DELAYS.slice(0, 3), [600, 'in 10 min'] as [number, string], ...DELAYS.slice(3)] as [v, l] (v)}<option value={v}>{l}</option>{/each}
                </select>
              {/if}
            {:else if a.type === 'scene'}
              <select class="input" bind:value={a.sceneId} aria-label="Shortcut">
                {#if !scenes.length}<option value="">No multi-step shortcuts yet</option>{/if}
                {#each scenes as s (s.id)}<option value={s.id}>{s.name}</option>{/each}
              </select>
            {:else if a.type === 'island_alert'}
              <input class="input grow" bind:value={a.text} maxlength="200" placeholder={'Alert text — {device} and {level} fill in'} aria-label="Alert text" />
            {:else if a.type === 'pause_media'}
              <select class="input" bind:value={a.target} aria-label="Where"><option value="this">Pause media on {host.here}</option><option value="all">Pause media on every PC</option></select>
            {:else if a.type === 'left_behind_alerts'}
              <select class="input" value={a.on ? '1' : ''} onchange={(e) => (a.on = !!e.currentTarget.value)} aria-label="On or off"><option value="1">Turn on left-behind alerts</option><option value="">Turn off left-behind alerts</option></select>
              <select class="input" bind:value={a.deviceId} aria-label="Phone">
                <option value={undefined}>on every phone</option>
                {#each phones as d (d.id)}<option value={d.id}>on {nameOf(d)}</option>{/each}
              </select>
            {:else}
              <span class="grow">{ACTIONS.find(([k]) => k === a.type)?.[1]}</span>
            {/if}
            <button type="button" class="ib sm press" onclick={() => draft!.actions.splice(j, 1)} aria-label="Remove action"><Icon name="close" size={14} /></button>
          </div>
        {/each}
        <div class="row foot">
          <select class="input" value="" onchange={(e) => { if (e.currentTarget.value) addAction(e.currentTarget.value as RuleAction['type']); e.currentTarget.value = ''; }} aria-label="Add an action">
            <option value="">Add an action…</option>
            {#each ACTIONS as [k, l] (k)}<option value={k}>{l}</option>{/each}
          </select>
        </div>
        <div class="row foot">
          <label class="inl grow"><button type="button" class="switch" role="switch" aria-checked={draft.enabled} aria-label="Enabled" onclick={() => (draft!.enabled = !draft!.enabled)}></button> On</label>
          {#if draft.id}<button type="button" class="btn sm danger press" onclick={() => save(true)} disabled={busy}><Icon name="trash" size={14} />Delete</button>{/if}
          <button type="button" class="btn sm press" onclick={() => (draft = null)}>Cancel</button>
          <button class="btn sm primary press" disabled={busy}>Save</button>
        </div>
      </form>
    {/if}

    <h3 class="label">Last runs</h3>
    <div class="group">
      {#if !runs.length}<div class="row"><small>Nothing has run yet.</small></div>{/if}
      {#each runs as r, i (i)}
        <div class="row"><Icon name={r.ok ? 'check' : 'close'} /><span class="grow">{r.name}<small>{when(r.time)} · {r.trigger} · {r.message}</small></span></div>
      {/each}
    </div>
  </div>
</Sheet>

<style>
  .ru { display: grid; gap: 12px; padding-top: 4px !important; }
  .lst { list-style: none; padding: 0; }
  .lst :global(.icon) { color: var(--muted); }
  .add { display: grid; grid-template-columns: repeat(auto-fill, minmax(220px, 1fr)); gap: 8px; }
  .tg { display: flex; align-items: center; gap: 10px; min-height: 52px; padding: 8px 12px; border-radius: var(--r-button); border: 1px solid var(--line); background: var(--bg); font-size: 13px; font-weight: 500; color: var(--text); text-align: left; }
  .tg:hover:not(:disabled) { background: var(--raised); }
  .tg:disabled { opacity: .5; }
  .tg span { flex: 1; display: grid; gap: 2px; }
  .tg small { color: var(--muted); font-weight: 400; font-size: 12px; }
  .tg :global(.icon) { color: var(--muted); flex: none; }
  .new { justify-self: start; }
  .full { color: var(--text); font-weight: 600; }
  .ed { padding: 4px 0; }
  .ed .row { flex-wrap: wrap; gap: 8px; }
  .ed .input { flex: 1 1 140px; width: auto; }
  .ed .num { flex: 0 0 72px; }
  .ed .time { flex: 0 0 120px; }
  .lbl { padding: 6px 14px 0; font-size: 12px; font-weight: 600; color: var(--muted); text-transform: uppercase; letter-spacing: .04em; }
  .inl { display: inline-flex; align-items: center; gap: 6px; flex-wrap: wrap; }
  .sub { padding: 0 14px; }
  .days { gap: 4px !important; }
  .days .chip[aria-pressed='true'] { background: color-mix(in srgb, var(--live) 16%, var(--raised)); color: var(--text); }
  .n { width: 20px; height: 20px; border-radius: 50%; display: grid; place-items: center; background: var(--raised); font-size: 11px; color: var(--muted); }
  .foot { gap: 8px; }
  .err { color: var(--danger); }
</style>
