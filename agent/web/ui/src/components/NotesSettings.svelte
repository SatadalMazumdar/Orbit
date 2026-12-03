<!-- SPDX-License-Identifier: GPL-3.0-or-later -->
<script lang="ts">
  // Settings → Notes (docs/NOTES.md): where the vault lives, sync with paired PCs (status per PC, Sync now), and
  // how AI agents reach it.
  import { onMount } from 'svelte';
  import Icon from './Icon.svelte';
  import QuietRows from './QuietRows.svelte';
  import RemoteAgents from './RemoteAgents.svelte'; // agents on other machines, PROTOCOL 46
  import { fmtWhen, vault, vaultLive, type VaultInfo, type VaultSettings } from '../lib/notes.svelte';
  import { agentLink, agentSettings, answerAgentLink, calibratePresence, loadAgentLink, presence, putAgentSettings, revokeAgentLink, type AgentSettings, type AgentSettingsPatch, type DeskPrint, type Presence, type Questions } from '../lib/agentmsg.svelte'; // docs/NOTES.md 6, PRESENCE.md, PROTOCOL.md 40
  import { isMuted, muteList, toggleMute } from '../lib/quiet';
  import { openSheet, toast } from '../lib/ui.svelte';

  let st = $state<VaultSettings | null>(null), info = $state<VaultInfo | null>(null), dir = $state(''), err = $state(''), busy = $state(false);
  async function load() {
    try { const [s, i] = await Promise.all([vault.settings(), vault.info()]); st = s; info = i; if (!dir || dir === st.dir) dir = s.dir || s.defaultDir; err = ''; }
    catch (e) { err = (e as Error).message; }
  }
  onMount(() => { load(); agentSettings().then((a) => (ag = a)).catch(() => { /* an older Orbit: no calls */ }); });
  // agents may call (docs/NOTES.md 6): shown at once, put back if the save fails
  let ag = $state<AgentSettings | null>(null), agBusy = $state(false);
  async function setAgent(patch: AgentSettingsPatch, msg: string) {
    if (!ag || agBusy) return;
    const before = ag;
    const { gaming, ...rest } = patch;
    ag = { ...ag, ...rest, gaming: gaming ? { ...ag.gaming, ...(gaming.auto !== undefined ? { auto: gaming.auto } : {}), ...(gaming.on !== undefined ? { on: gaming.on } : {}) } : ag.gaming }; agBusy = true;
    try { ag = await putAgentSettings(patch); toast(msg); } catch (e) { ag = before; toast((e as Error).message, { error: true }); }
    finally { agBusy = false; }
  }
  // muted agents: the ones that wrote, and muted ones that never did (so they can be unmuted)
  const muteNames = $derived(ag ? muteList(ag.known, ag.muted) : []);
  function mute(name: string) {
    if (!ag) return;
    const on = isMuted(ag.muted, name);
    setAgent({ muted: toggleMute(ag.muted, name) }, on ? `${name} can reach you again` : `${name} muted`);
  }
  // Orbit's MCP server (docs/PROTOCOL.md 40): allowed once, revocable; a request waiting for Allow shows here too
  let linkBusy = $state(false);
  onMount(loadAgentLink);
  async function linkDo(f: () => Promise<void>, msg: string) {
    if (linkBusy) return;
    linkBusy = true;
    try { await f(); toast(msg); } catch (e) { toast((e as Error).message, { error: true }); } finally { linkBusy = false; }
  }
  const QUESTIONS: { id: Questions; label: string }[] = [{ id: 'auto', label: 'Through Forge when installed' }, { id: 'orbit', label: 'Always Orbit' }];
  // At my PC? (docs/PRESENCE.md): agents put things on this screen while you're here and call your phone when you're away.
  let pres = $state<Presence | null>(null), desk = $state<DeskPrint | null>(null), calBusy = $state(false);
  const loadPresence = () => presence().then((r) => { pres = r.presence; desk = Object.values(r.desk)[0] || null; }).catch(() => { /* an older Orbit */ });
  onMount(loadPresence);
  async function calibrate() {
    calBusy = true;
    try {
      const r = await calibratePresence();
      const d = Object.values(r.saved)[0];
      toast(d ? `Desk benchmark saved: ${Math.round(d.dbm)} dBm ±${Math.round(d.band)}` : 'Desk benchmark saved');
      await loadPresence();
    } catch (e) { toast((e as Error).message, { error: true }); }
    finally { calBusy = false; }
  }
  let seen = vaultLive.tick;
  $effect(() => { const t = vaultLive.tick; if (t !== seen) { seen = t; vault.info().then((i) => (info = i)).catch(() => {}); } });

  async function put(patch: { dir?: string; sync?: boolean }, msg: string) {
    busy = true;
    try { st = await vault.putSettings(patch); dir = st.dir || st.defaultDir; toast(msg); info = await vault.info().catch(() => info); }
    catch (e) { toast((e as Error).message, { error: true }); }
    finally { busy = false; }
  }
  async function syncNow() {
    busy = true;
    try { await vault.syncNow(); toast('Syncing with your PCs'); setTimeout(load, 2500); } catch (e) { toast((e as Error).message, { error: true }); }
    finally { busy = false; }
  }
  async function toDrive() {
    if (!st?.drive) return;
    busy = true;
    try {
      const r = await vault.relocate({ drive: true });
      st = await vault.settings(); dir = st.dir; info = await vault.info().catch(() => info);
      toast(`Notes now in Google Drive · ${r.copied} copied${r.same ? `, ${r.same} already there` : ''}${r.conflicts ? `, ${r.conflicts} kept as conflict copies` : ''}`);
    } catch (e) { toast((e as Error).message, { error: true }); }
    finally { busy = false; }
  }
  const changed = $derived(!!st && dir.trim() !== '' && dir.trim() !== (st.dir || st.defaultDir));
</script>

{#if err}<p class="err" role="alert">{err}</p>{/if}
<div class="group">
  <div class="row"><Icon name="note" /><span class="grow">Notes<small>Markdown notes, shared files and databases in one folder — the same folder works in Obsidian. {info ? `${info.notes} notes · ${info.files} files.` : ''}</small></span>
    <button type="button" class="btn sm press" onclick={() => openSheet('notes')}>Open</button></div>
  <div class="row col" id="s-n-dir"><span class="grow">Vault folder<small>Moving it starts a new vault there (the old folder stays as it is). An existing Obsidian vault works too.</small></span>
    <div class="dir">
      <input class="input mono" bind:value={dir} placeholder={st?.defaultDir || ''} aria-label="Vault folder" spellcheck="false" />
      <button type="button" class="btn sm press" disabled={!changed || busy} onclick={() => put({ dir: dir.trim() }, 'Vault folder changed')}>Save</button>
      {#if st?.dir && st.dir !== st.defaultDir}<button type="button" class="btn sm ghost press" disabled={busy} onclick={() => put({ dir: '' }, 'Back to the default folder')}>Default</button>{/if}
    </div>
  </div>
</div>

<h3 class="label sp">Google Drive</h3>
<div class="group" id="s-n-drive">
  {#if st?.inDrive}
    <div class="row"><Icon name="check" /><span class="grow">Stored in Google Drive<small>Drive backs your notes up and keeps their history. AI apps with a Google Drive connector (Claude, ChatGPT, Gemini) can read them. Other PCs: press “Store in Google Drive” there too and they share this same folder.</small></span></div>
  {:else if st?.drive}
    <div class="row"><Icon name="upload" /><span class="grow">Store in Google Drive<small>Copies your notes and files to <span class="mono">{st.drive}\Orbit Vault</span> and uses it from now on (nothing there is overwritten; this folder stays as a copy). Drive backs it up, and Claude, ChatGPT or Gemini can read it through their Google Drive connector.</small></span>
      <button type="button" class="btn sm primary press" disabled={busy} onclick={toDrive}>{busy ? 'Copying…' : 'Store in Google Drive'}</button></div>
  {:else}
    <div class="row"><Icon name="upload" /><span class="grow">Google Drive<small>Install Google Drive for desktop and sign in, then come back here to keep your notes in Drive — backed up, with history, and readable by Claude, ChatGPT and Gemini through their Google Drive connector.</small></span>
      <button type="button" class="btn sm ghost press" disabled={busy} onclick={load}>Check again</button></div>
  {/if}
</div>

<h3 class="label sp">Sync</h3>
<div class="group">
  <div class="row" id="s-n-sync"><Icon name="swap" /><span class="grow">Sync with my PCs<small>Your other paired PCs running Orbit keep the same notes and files. Phones read and write them through Orbit. If two PCs change the same note, the newer change wins and the other is kept as a “conflict” copy.</small></span>
    <button type="button" class="switch" role="switch" aria-checked={!!st?.sync} aria-label="Sync with my PCs" disabled={!st || busy} onclick={() => st && put({ sync: !st.sync }, st.sync ? 'Notes sync off' : 'Notes sync on')}></button></div>
  {#if st?.sync}
    {#each info?.sync.peers || [] as p (p.id)}
      <div class="row"><Icon name="pc" /><span class="grow">{p.name}<small class:bad={!!p.lastError}>{p.shared ? 'Same Google Drive folder — Drive keeps it in sync' : p.lastError ? p.lastError : p.lastSync ? `Synced ${fmtWhen(typeof p.lastSync === 'number' ? p.lastSync : Date.parse(p.lastSync))}` : 'Not synced yet'}{p.pending ? ` · ${p.pending} to go` : ''}</small></span></div>
    {:else}
      <div class="row"><span class="grow"><small>No other PC to sync with yet. Pair a PC running Orbit (Settings → Pair a device).</small></span></div>
    {/each}
    <div class="row"><span class="grow"><small>Sync runs every 20 seconds and right after a change.</small></span><button type="button" class="btn sm press" disabled={busy} onclick={syncNow}>Sync now</button></div>
  {/if}
</div>

<h3 class="label sp">For AI agents</h3>
<div class="group">
  <div class="row" id="s-n-ai"><Icon name="sparkles" /><span class="grow">Claude Code, Codex and other agents<small>Add Orbit’s MCP server to your agent (<span class="mono">Orbit mcp</span>, e.g. <span class="mono">claude mcp add orbit -- Orbit mcp</span>). Agents keep notes, logs and databases here (notes_search, notes_read, notes_write, db_query, files_put…) and can reach you: <span class="mono">ask</span> puts a question on your screen and waits for the answer, <span class="mono">alert</span> shows an important message on the island, <span class="mono">report</span> leaves a completion report in the Agent inbox and in Notes, and <span class="mono">call_me</span> calls you with a question as a priority call. The first time, Orbit asks you to allow “Orbit MCP”.</small></span></div>
  <div class="row" id="s-n-link"><Icon name="lock" /><span class="grow">Orbit MCP<small>{agentLink.v.pending ? 'Asks to use Orbit: notifications, island cards, questions, calls and your notes. Only programs on this computer can ask.' : agentLink.v.connected ? `Connected${agentLink.v.addedAt ? ` since ${new Date(agentLink.v.addedAt).toLocaleDateString()}` : ''}. Revoke stops every agent until you allow it again.` : 'Not connected. The first agent call asks you to allow it.'}</small></span>
    {#if agentLink.v.pending}
      {@const rq = agentLink.v.pending.request}
      <button type="button" class="btn sm press" disabled={linkBusy} onclick={() => linkDo(() => answerAgentLink(rq, false), 'Denied')}>Deny</button>
      <button type="button" class="btn sm primary press" disabled={linkBusy} onclick={() => linkDo(() => answerAgentLink(rq, true), 'Orbit MCP connected')}>Allow</button>
    {:else if agentLink.v.connected}
      <button type="button" class="btn sm press" disabled={linkBusy} onclick={() => linkDo(revokeAgentLink, 'Orbit MCP revoked')}>Revoke</button>
    {/if}</div>
  <RemoteAgents />
  <div class="row" id="s-n-presence"><Icon name="phone" /><span class="grow">At my PC or away<small>Agents show things on this screen while you’re here and call your phone when you’re away. Typing or the mouse means here; when this PC is idle, Orbit checks your phone’s Wi-Fi signal and Bluetooth against a benchmark taken with the phone next to the PC. {desk ? `Benchmark: ${Math.round(desk.mean)} dBm${desk.bt ? ', Bluetooth reachable' : ''}.` : 'No benchmark yet.'}{pres ? ` Now: ${pres.atPC ? 'at the PC' : 'away'} — ${pres.reason}` : ''}</small></span>
    <button type="button" class="btn sm press" disabled={calBusy} onclick={calibrate}>{calBusy ? 'Measuring…' : desk ? 'Measure again' : 'Put phone next to PC'}</button></div>
  {#if ag}
    <div class="row" id="s-n-questions"><Icon name="help" /><span class="grow">Questions from AI agents<small>{ag.questions === 'orbit' ? 'Orbit asks you every agent’s questions, also when Forge is installed.' : 'When Forge is installed on this computer, agents ask you their questions through Forge; Orbit still sends their news and calls. Without Forge, Orbit asks.'}</small></span>
      <select class="input sel" aria-label="Questions from AI agents" value={ag.questions} disabled={agBusy} onchange={(e) => { const q = (e.currentTarget as HTMLSelectElement).value as Questions; setAgent({ questions: q }, q === 'orbit' ? 'Orbit asks the questions' : 'Questions go through Forge when it’s installed'); }}>
        {#each QUESTIONS as q (q.id)}<option value={q.id}>{q.label}</option>{/each}
      </select></div>
    <div class="row" id="s-n-calls"><Icon name="call" /><span class="grow">Agents can call me<small>An agent can message you (a question you answer from any device) or call you with it. Your phones ring like an incoming call. One call per question, a few an hour at most.</small></span>
      <button type="button" class="switch" role="switch" aria-checked={ag.calls} aria-label="Agents can call me" disabled={agBusy} onclick={() => ag && setAgent({ calls: !ag.calls }, ag.calls ? 'Agents can’t call you anymore' : 'Agents can call you')}></button></div>
    <div class="row" id="s-n-priority" class:off={!ag.calls}><Icon name="alert" /><span class="grow">Calls break through<small>Agent calls are priority calls: they ring through Silent, Do Not Disturb and Focus, at full volume. Agents are told to call only when it can’t wait. Off: calls respect Silent, Do Not Disturb and Focus.{ag.calls ? '' : ' Needs “Agents can call me”.'}</small></span>
      <button type="button" class="switch" role="switch" aria-checked={ag.calls && ag.priority} aria-label="Calls break through" disabled={agBusy || !ag.calls} onclick={() => ag && setAgent({ priority: !ag.priority }, ag.priority ? 'Agent calls respect Silent now' : 'Agent calls break through')}></button></div>
    <div class="row" id="s-n-bypass" class:off={!ag.calls}><Icon name="bell" /><span class="grow">Alarm mode (bypass)<small>Every agent call is an alarm, and the agent may call again every 2 minutes until you answer.{ag.calls ? '' : ' Needs “Agents can call me”.'}</small></span>
      <button type="button" class="switch" role="switch" aria-checked={ag.calls && ag.bypass} aria-label="Alarm mode" disabled={agBusy || !ag.calls} onclick={() => ag && setAgent({ bypass: !ag.bypass }, ag.bypass ? 'Alarm mode off' : 'Agent calls are alarms now')}></button></div>
    <!-- when agents stay quiet (docs/NOTES.md 6): messages wait in the Agent inbox -->
    <QuietRows quiet={ag.quiet} save={(quiet, msg) => setAgent({ quiet }, msg)} what="AI agents" hoursId="s-n-quiet" pauseId="s-n-pause" disabled={agBusy}
      hoursText={`Every day in these hours agents show nothing, here or on your phones, and normal calls don’t ring. Messages wait in the Agent inbox; Orbit tells you once when the hours end.${ag.calls && ag.priority && ag.quietPriority ? ' A call still rings.' : ''} Set them to your sleep schedule.`}
      pauseText="The same, once: for an hour or until the morning." />
    <div class="row" id="s-n-quiet-priority" class:off={!ag.calls || !ag.priority}><Icon name="alert" /><span class="grow">Priority calls get through quiet time<small>In quiet hours, a pause or gaming mode, an agent’s call still rings you. Off: nothing rings until the quiet time ends.{ag.calls && ag.priority ? '' : ' Needs “Calls break through”.'}</small></span>
      <button type="button" class="switch" role="switch" aria-checked={ag.calls && ag.priority && ag.quietPriority} aria-label="Priority calls get through quiet time" disabled={agBusy || !ag.calls || !ag.priority} onclick={() => ag && setAgent({ quietPriority: !ag.quietPriority }, ag.quietPriority ? 'Nothing rings in quiet time' : 'Emergencies can ring in quiet time')}></button></div>
    <!-- gaming mode (docs/NOTES.md 6): agents stay quiet, only priority calls ring -->
    <div class="row" id="s-n-gaming"><Icon name="gamepad" /><span class="grow">Gaming mode<small>Agents show nothing and normal calls don’t ring; messages wait in the Agent inbox. {ag.quietPriority && ag.priority ? 'Only a call rings your phone.' : 'Nothing rings.'} {ag.gaming.on && ag.gaming.until ? `On until ${new Date(ag.gaming.until).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })}.` : ag.gamingNow ? 'On now: a full-screen game is running.' : ''}</small></span>
      {#if ag.gaming.on}
        <button type="button" class="btn sm press" disabled={agBusy} onclick={() => setAgent({ gaming: { on: false } }, 'Gaming mode off')}>Turn off</button>
      {:else}
        <button type="button" class="btn sm press" disabled={agBusy} onclick={() => setAgent({ gaming: { on: true, hours: 3 } }, 'Gaming mode for 3 hours')}>On for 3 h</button>
      {/if}</div>
    <div class="row" id="s-n-gaming-auto"><Icon name="app_window" /><span class="grow">Gaming mode during full-screen games<small>Turns on by itself while a game or another app runs full screen on this PC (Windows), and off when it closes.</small></span>
      <button type="button" class="switch" role="switch" aria-checked={ag.gaming.auto} aria-label="Gaming mode during full-screen games" disabled={agBusy} onclick={() => ag && setAgent({ gaming: { auto: !ag.gaming.auto } }, ag.gaming.auto ? 'Full-screen games don’t change anything' : 'Gaming mode during full-screen games')}></button></div>
    <div class="row" id="s-n-fullpage"><Icon name="app_window" /><span class="grow">Open alerts and calls over everything<small>An agent’s alert or call opens Orbit on top of what you’re doing. Off (recommended): it shows on the island and as a notification; Open brings up the page. Questions always stay on the island.</small></span>
      <button type="button" class="switch" role="switch" aria-checked={ag.fullPage} aria-label="Open alerts and calls over everything" disabled={agBusy} onclick={() => ag && setAgent({ fullPage: !ag.fullPage }, ag.fullPage ? 'Alerts and calls stay on the island' : 'Alerts and calls open Orbit over everything')}></button></div>
    <div class="row col" id="s-n-muted"><Icon name="mute" /><span class="grow">Muted agents<small>A muted agent’s messages only go to the Agent inbox: nothing shows, nothing rings, on any device.</small></span>
      {#if muteNames.length}
        <ul class="ml" aria-label="Agents">
          {#each muteNames as n (n)}
            <li><span class="grow">{n}</span>
              <button type="button" class="switch" role="switch" aria-checked={isMuted(ag.muted, n)} aria-label={`Mute ${n}`} disabled={agBusy} onclick={() => mute(n)}></button></li>
          {/each}
        </ul>
      {:else}
        <small class="none">Agents that message you appear here.</small>
      {/if}
    </div>
  {/if}
</div>

<style>
  .sp { margin: 18px 0 8px; display: block; }
  .sel { width: auto; min-height: 32px; padding: 4px 8px; font-size: 13px; }
  .row.col { flex-wrap: wrap; }
  .dir { display: flex; gap: 6px; flex: 1 1 100%; flex-wrap: wrap; }
  .dir .input { flex: 1 1 240px; min-height: 34px; padding: 6px 10px; font-size: 12.5px; }
  .bad { color: var(--bad); }
  .row.off > .grow, .row.off > :global(svg) { opacity: .55; }
  .switch:disabled { opacity: .5; cursor: default; }
  .ml { flex: 1 1 100%; list-style: none; padding: 0; margin: 0; display: grid; gap: 2px; }
  .ml li { display: flex; align-items: center; gap: 10px; padding: 6px 0 6px 32px; font-size: 13px; }
  .ml .grow { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .none { flex: 1 1 100%; padding-left: 32px; color: var(--muted); }
</style>
