<!-- SPDX-License-Identifier: GPL-3.0-or-later -->
<script lang="ts">
  // First-run setup on Windows and macOS (docs/ONBOARDING.md 1): Welcome → Tailscale → Network & firewall →
  // Permissions → Your phone → Connection test → Done. Each slide is a checklist whose rows turn green from real
  // checks (GET /api/setup), with a Fix per row. Checks re-run every 3 s while a slide has a row to fix and when the
  // window regains focus (the user comes back from System Settings). Skip never blocks.
  import { onMount, untrack } from 'svelte';
  import { fade, fly } from 'svelte/transition';
  import Icon from '../Icon.svelte';
  import OrbitRing from '../OrbitRing.svelte';
  import PairCode from '../PairCode.svelte';
  import CheckRow from './CheckRow.svelte';
  import PhoneSend from './PhoneSend.svelte';
  import { isPhone } from '../../lib/devices';
  import { loadPaired } from '../../lib/paired.svelte';
  import { KG, save } from '../../lib/prefs';
  import { host, session } from '../../lib/session.svelte';
  import { devices, loadDevices } from '../../lib/store.svelte';
  import { closeSheet, openGuide, reduced, setOnboarded } from '../../lib/ui.svelte';
  import type { RingModel } from '../../lib/ring';
  import {
    SLIDES, SLIDE_TITLE, checksFor, getSetup, mergeChecks, newPhone, runFix, runTest, shouldPoll, slideComplete, summary, testRow,
    type Check, type SetupInfo, type TestResult,
  } from '../../lib/setup';

  let { info = null }: { info?: SetupInfo | null } = $props();

  let i = $state(0), dir = $state(1);
  let checks = $state<Check[] | null>(null), loadErr = $state(''), checking = $state(false);
  let fixing = $state<Record<string, boolean>>({}), fixErr = $state<Record<string, string>>({});
  let results = $state<TestResult[] | null>(null), testing = $state(false), testErr = $state('');
  let paired = $state('');
  const slide = $derived(SLIDES[i]);
  const rows = $derived(checksFor(checks, slide));
  const complete = $derived(slideComplete(slide, checks, results));
  const sum = $derived(summary(checks));
  const ms = (n: number) => (reduced() ? 0 : n);

  // the agent's first answer (Onboarding fetched it to pick this flow)
  $effect(() => { if (info && !checks) checks = info.checks; });

  let inflight: Promise<void> | null = null;
  function refresh(): Promise<void> {
    if (inflight) return inflight;
    checking = true;
    inflight = (async () => {
      try {
        const r = await getSetup();
        if (r) { checks = r.checks; loadErr = ''; }
      } catch (e) { loadErr = (e as Error).message; }
      checking = false;
      inflight = null;
    })();
    return inflight;
  }

  async function fix(c: Check) {
    if (!c.fix || fixing[c.id]) return;
    fixing[c.id] = true;
    delete fixErr[c.id];
    const r = await runFix(c.fix.id);
    if (r.ok) { if (r.checks?.length) checks = mergeChecks(checks, r.checks); }
    else fixErr[c.id] = r.error || 'That didn’t work';
    fixing[c.id] = false;
  }

  async function test() {
    if (testing) return;
    testing = true;
    testErr = '';
    try { results = await runTest(); } catch (e) { testErr = (e as Error).message; }
    testing = false;
  }

  function go(to: number) {
    if (to < 0 || to >= SLIDES.length || to === i) return;
    dir = to > i ? 1 : -1;
    i = to;
  }
  const next = () => go(i + 1), back = () => go(i - 1);

  // entering a slide: check again (the test slide runs its test once)
  $effect(() => {
    const s = slide;
    untrack(() => { if (s === 'test') { if (!results) test(); } else if (s !== 'welcome') refresh(); });
  });
  // every 3 s while the slide has a row still to fix
  $effect(() => {
    if (!shouldPoll(slide, checks)) return;
    const t = setInterval(() => { if (document.visibilityState === 'visible') refresh(); }, 3000);
    return () => clearInterval(t);
  });

  // "Your phone": a newly paired phone (PairCode, the paired list, the devices store) → next slide by itself
  let before: Set<string> | null = null, beforeDev: Set<string> | null = null, advanceT = 0;
  const phoneIds = () => new Set(devices().filter((d) => isPhone(d) && d.source === 'report').map((d) => d.id));
  function gotPhone(name: string) {
    if (paired || slide !== 'phone') return;
    paired = name;
    loadDevices(true);
    advanceT = window.setTimeout(() => { if (slide === 'phone') go(SLIDES.indexOf('test')); }, ms(1100) || 600);
  }
  $effect(() => {
    if (slide !== 'phone') { before = beforeDev = null; return; }
    let stop = false;
    untrack(() => {
      beforeDev = phoneIds();
      loadPaired().then((l) => { if (!stop) before = new Set(l.map((p) => p.id)); });
    });
    const t = setInterval(async () => {
      if (!before) return;
      const l = await loadPaired();
      const p = before && newPhone(before, l);
      if (p && !stop) gotPhone(p.name);
    }, 3000);
    return () => { stop = true; clearInterval(t); };
  });
  $effect(() => {
    if (slide !== 'phone' || !beforeDev) return;
    const d = devices().find((x) => isPhone(x) && x.source === 'report' && !beforeDev!.has(x.id));
    if (d) gotPhone(d.name || 'Your phone');
  });

  // the welcome rings light up one after another
  let lit = $state(0);
  $effect(() => { if (slide !== 'welcome') return; const t = setInterval(() => (lit = Math.min(3, lit + 1)), 450); return () => clearInterval(t); });
  const demo = (on: boolean, fill: number, charging = false): RingModel => ({ fill, tone: on ? 'live' : 'off', thin: false, charging: on && charging, online: on, level: fill * 100, label: '' });
  const sumRing = $derived<RingModel>({
    fill: sum.total ? sum.ready / sum.total : 1, tone: sum.remaining.some((c) => c.state === 'bad') ? 'bad' : sum.remaining.length ? 'warn' : 'live',
    thin: false, charging: false, online: true, level: null, label: `${sum.ready} of ${sum.total} ready`,
  });

  onMount(() => {
    const focus = () => { if (slide !== 'welcome' && slide !== 'test') refresh(); };
    const vis = () => { if (document.visibilityState === 'visible') focus(); };
    addEventListener('focus', focus);
    document.addEventListener('visibilitychange', vis);
    return () => { removeEventListener('focus', focus); document.removeEventListener('visibilitychange', vis); clearTimeout(advanceT); };
  });

  // this version's notes count as seen: What's new is for updates, not the first run (as the old welcome did)
  function done() { setOnboarded(); save(KG.seenVersion, session.boot?.version || ''); }
  function finish() { done(); closeSheet(); }
  function quick() { done(); openGuide('first'); }

  const intro: Record<string, string> = {
    tailscale: `Orbit talks to your phones and other PCs over Tailscale, a private network only your devices are on.`,
    network: `Let your other devices reach Orbit on ${host.here}.`,
    permissions: `What ${host.osName} needs to allow so Orbit can lock, show the screen and start with ${host.here}.`,
    phone: `Pair your phone: scan the code, or have ${host.here} send the request straight to it.`,
    test: `Orbit tries to reach each of your devices now.`,
  };
</script>

<div class="ob" role="dialog" aria-modal="true" aria-label="Set up Orbit">
  <div class="dots" aria-label={`Step ${i + 1} of ${SLIDES.length}: ${SLIDE_TITLE[slide]}`}>
    {#each SLIDES as s, k (s)}<i class:on={k <= i} class:cur={k === i}></i>{/each}
  </div>
  {#key i}
    <div class="pane" class:wide={slide === 'phone'} in:fly={{ x: 30 * dir, duration: ms(300), delay: ms(120) }} out:fade={{ duration: ms(100) }}>
      {#if slide === 'welcome'}
        <div class="rings">
          <OrbitRing ring={demo(lit > 0, 1)} icon="pc" size={64} />
          <OrbitRing ring={demo(lit > 1, 0.64, true)} icon="phone" size={84} hero />
          <OrbitRing ring={demo(lit > 2, 0.8)} icon="laptop" size={64} />
        </div>
        <h1>Welcome to Orbit</h1>
        <p class="muted">Let’s get {host.here} ready. About two minutes.</p>
        <button type="button" class="btn primary wide press" onclick={next}>Start<Icon name="arrow_right" size={16} /></button>
      {:else if slide === 'done'}
        <div class="sum">
          <OrbitRing ring={sumRing} icon={host.mac ? 'laptop' : 'pc'} size={96} hero />
        </div>
        <h1>{sum.remaining.length ? `${sum.ready} of ${sum.total} ready` : paired ? `${paired} is in orbit` : 'You’re set'}</h1>
        <p class="muted">{sum.remaining.length ? 'Orbit works now; these can be fixed any time from here or Settings.' : `Press ${host.mod} K or just type to run anything (“lock laptop”, “sleep desk in 30”).`}</p>
        {#if sum.remaining.length}
          <div class="card list">
            {#each sum.remaining as c (c.id)}
              <CheckRow state={c.state} title={c.title} detail={c.detail} fix={c.fix?.label} busy={fixing[c.id]} error={fixErr[c.id]} onfix={() => fix(c)} />
            {/each}
          </div>
        {/if}
        <button type="button" class="btn primary wide press" onclick={finish}>Open Orbit</button>
        <button type="button" class="btn ghost wide press" onclick={quick}><Icon name="play" size={16} />See what Orbit can do</button>
      {:else}
        <h1>{SLIDE_TITLE[slide]}</h1>
        <p class="muted">{intro[slide]}</p>
        {#if slide === 'phone'}
          {#if paired}
            <div class="paired"><span class="done"><Icon name="check" size={30} stroke={3} /></span><p><b>{paired}</b> is paired.</p></div>
          {:else}
            <div class="two">
              <section class="card">
                <h2><Icon name="qr" size={16} />Scan the QR</h2>
                <PairCode auto onpaired={gotPhone} />
              </section>
              <section class="card">
                <h2><Icon name="send" size={16} />Send to my phone</h2>
                <p class="hint">Your phone asks to pair with {host.here}. Orbit must be open on it.</p>
                <PhoneSend />
              </section>
            </div>
          {/if}
        {:else if slide === 'test'}
          <div class="card list" aria-live="polite">
            {#if results?.length}
              {#each results as r ((r.id || r.ip) + r.name)}
                {@const t = testRow(r)}
                <CheckRow state={testing ? 'checking' : t.state} title={t.title} detail={`${r.kind === 'pc' ? 'PC' : 'phone'} · ${t.detail}`} />
              {/each}
            {:else if testing}
              <CheckRow state="checking" title="Testing connections…" detail="Up to 8 seconds" />
            {:else}
              <CheckRow state="unknown" title={testErr ? 'The test didn’t run' : 'No devices to test yet'} detail={testErr || 'Pair a phone first, then test again.'} />
            {/if}
          </div>
          {#if testErr && results?.length}<p class="err">{testErr}</p>{/if}
        {:else}
          <div class="card list" aria-live="polite">
            {#if checks === null}
              <CheckRow state={loadErr ? 'unknown' : 'checking'} title={loadErr ? 'Couldn’t check' : 'Checking…'} detail={loadErr} />
            {:else if !rows.length}
              <CheckRow state="ok" title="Nothing to do here" />
            {:else}
              {#each rows as c (c.id)}
                <CheckRow state={c.state} title={c.title} detail={c.detail} optional={c.optional} fix={c.fix?.label} busy={fixing[c.id]} error={fixErr[c.id]} onfix={() => fix(c)} />
              {/each}
            {/if}
          </div>
        {/if}
      {/if}
    </div>
  {/key}
  {#if slide !== 'welcome'}
    <nav class="bar" class:wide={slide === 'phone'}>
      <button type="button" class="btn ghost press" onclick={back}><Icon name="chevron_left" size={16} />Back</button>
      <span class="sp"></span>
      {#if slide === 'test'}
        <button type="button" class="btn ghost press" onclick={test} disabled={testing}>{#if testing}<span class="spin"></span>{:else}<Icon name="refresh" size={15} />{/if}Test again</button>
      {:else}
        <button type="button" class="btn ghost press" onclick={refresh} disabled={checking}>{#if checking}<span class="spin"></span>{:else}<Icon name="refresh" size={15} />{/if}Check again</button>
      {/if}
      {#if slide !== 'done'}
        {#if complete}
          <button type="button" class="btn primary press" onclick={next}>Next<Icon name="arrow_right" size={16} /></button>
        {:else}
          <button type="button" class="btn press" onclick={next}>{slide === 'phone' ? 'Later' : 'Skip'}<Icon name="chevron_right" size={16} /></button>
        {/if}
      {/if}
    </nav>
  {/if}
</div>

<style>
  .ob {
    position: fixed; inset: 0; z-index: 50; background: var(--bg); display: grid; grid-template-rows: 1fr auto; justify-items: center;
    padding: 44px 20px 16px; overflow-y: auto; view-transition-name: vt-sheet;
  }
  .dots { position: absolute; top: 18px; left: 0; right: 0; display: flex; justify-content: center; gap: 6px; }
  .dots i { width: 6px; height: 6px; border-radius: 3px; background: var(--line); transition: width var(--dur-smooth) var(--ease-smooth), background-color var(--dur-smooth); }
  .dots i.on { background: color-mix(in srgb, var(--live) 45%, var(--line)); }
  .dots i.cur { background: var(--live); width: 18px; }
  .pane { grid-row: 1; grid-column: 1; align-self: center; width: min(420px, 100%); display: grid; justify-items: center; gap: 14px; text-align: center; padding: 8px 0 16px; }
  .pane.wide { width: min(760px, 100%); }
  .rings { display: flex; align-items: center; gap: 18px; margin-bottom: 8px; }
  .sum { margin-bottom: 4px; }
  h1 { font-size: 22px; font-weight: 600; letter-spacing: -.01em; }
  h2 { display: flex; align-items: center; gap: 8px; font-size: var(--fs-label); font-weight: 600; }
  h2 :global(.icon) { color: var(--live); }
  .muted { font-size: 14px; line-height: 1.5; max-width: 46ch; }
  .card { width: 100%; border-radius: var(--r-card); background: var(--surface); }
  .list { overflow: hidden; }
  .two { width: 100%; display: grid; grid-template-columns: repeat(auto-fit, minmax(280px, 1fr)); gap: 12px; align-items: start; }
  .two section { display: grid; gap: 8px; padding: 16px 16px 8px; text-align: center; justify-items: stretch; }
  .two section h2 { justify-content: center; }
  .paired { display: grid; justify-items: center; gap: 10px; }
  .done { display: grid; place-items: center; width: 64px; height: 64px; border-radius: 50%; background: var(--live); color: var(--accent-text); animation: pop var(--dur-bouncy) var(--ease-bouncy); }
  .bar { grid-row: 2; width: min(420px, 100%); display: flex; align-items: center; gap: 6px; padding-top: 8px; }
  .bar.wide { width: min(760px, 100%); }
  .sp { flex: 1; }
  @media (max-width: 380px) { .bar :global(.btn) { padding: 0 10px; } }
  @keyframes pop { from { transform: scale(.3); opacity: 0; } }
</style>
