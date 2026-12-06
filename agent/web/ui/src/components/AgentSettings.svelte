<!-- SPDX-License-Identifier: GPL-3.0-or-later -->
<script lang="ts">
  // Settings → AI agents (docs/NOTES.md 6, PRESENCE.md, PROTOCOL.md 40 and 46): connect an agent to Orbit's MCP
  // server, agents on other machines, how agents reach you (here or away, questions, calls), when they stay quiet
  // (quiet hours, pause, gaming mode) and muted agents. The n-* ids are deep links and search anchors (lib/settings.ts).
  import { onMount } from 'svelte';
  import Icon from './Icon.svelte';
  import QuietRows from './QuietRows.svelte';
  import RemoteAgents from './RemoteAgents.svelte'; // agents on other machines, PROTOCOL 46
  import { agentLink, agentSettings, answerAgentLink, calibratePresence, loadAgentLink, presence, putAgentSettings, revokeAgentLink, type AgentSettings, type AgentSettingsPatch, type DeskPrint, type Presence, type Questions } from '../lib/agentmsg.svelte';
  import { isMuted, muteList, toggleMute } from '../lib/quiet';
  import { host } from '../lib/session.svelte';
  import { toast } from '../lib/ui.svelte';

  // what agents may do (docs/NOTES.md 6): shown at once, put back if the save fails
  let ag = $state<AgentSettings | null>(null), agBusy = $state(false);
  onMount(() => { agentSettings().then((a) => (ag = a)).catch(() => { /* an older Orbit: no calls */ }); });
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
  const QUESTIONS: { id: Questions; label: string }[] = [{ id: 'auto', label: 'Forge when installed' }, { id: 'orbit', label: 'Always Orbit' }];
  // At my PC? (docs/PRESENCE.md): agents put things on this screen while you're here and call your phone when you're away.
  let pres = $state<Presence | null>(null), desk = $state<DeskPrint | null>(null), calBusy = $state(false);
  const loadPresence = () => presence().then((r) => { pres = r.presence; desk = Object.values(r.desk)[0] || null; }).catch(() => { /* an older Orbit */ });
  onMount(loadPresence);
  async function calibrate() {
    calBusy = true;
    try {
      const r = await calibratePresence();
      const d = Object.values(r.saved)[0];
      toast(d ? `Benchmark saved: ${Math.round(d.dbm)} dBm ±${Math.round(d.band)}` : 'Benchmark saved');
      await loadPresence();
    } catch (e) { toast((e as Error).message, { error: true }); }
    finally { calBusy = false; }
  }
  const hm = (iso: string) => new Date(iso).toLocaleTimeString([], { hour: 'numeric', minute: '2-digit' });
</script>

<h3 class="label first">Connect</h3>
<div class="group">
  <div class="row" id="s-n-ai"><Icon name="sparkles" /><span class="grow">Connect an agent
    <small>Add Orbit’s MCP server to Claude Code, Codex or another agent: <span class="mono">claude mcp add orbit -- Orbit mcp</span></small>
    <small>The agent can then use your notes and databases, ask you questions, show alerts, leave reports and call you.</small>
    <small>Orbit asks you to allow it the first time.</small></span></div>
  <div class="row" id="s-n-link"><Icon name="lock" /><span class="grow">Orbit MCP connection<small>{agentLink.v.pending ? 'An agent on this computer wants to use Orbit: notifications, island cards, questions, calls and your notes.' : agentLink.v.connected ? `Connected${agentLink.v.addedAt ? ` since ${new Date(agentLink.v.addedAt).toLocaleDateString()}` : ''}. Revoking access cuts off every agent until you allow it again.` : 'Not connected. Orbit asks you when an agent first connects.'}</small></span>
    {#if agentLink.v.pending}
      {@const rq = agentLink.v.pending.request}
      <button type="button" class="btn sm press" disabled={linkBusy} onclick={() => linkDo(() => answerAgentLink(rq, false), 'Orbit MCP denied')}>Deny</button>
      <button type="button" class="btn sm primary press" disabled={linkBusy} onclick={() => linkDo(() => answerAgentLink(rq, true), 'Orbit MCP connected')}>Allow</button>
    {:else if agentLink.v.connected}
      <button type="button" class="btn sm press" disabled={linkBusy} onclick={() => linkDo(revokeAgentLink, 'Access revoked')}>Revoke access</button>
    {/if}</div>
  <RemoteAgents />
</div>

<h3 class="label">How agents reach you</h3>
<div class="group">
  <div class="row" id="s-n-presence"><Icon name="phone" /><span class="grow">At my PC or away
    <small>Agents show things here while you’re at {host.here}, and call your phone when you’re away.</small>
    <small>When {host.here} is idle, Orbit compares your phone’s Wi-Fi signal and Bluetooth with a benchmark. Take it with the phone next to {host.here}.</small>
    <small>{desk ? `Benchmark: ${Math.round(desk.mean)} dBm${desk.bt ? ', Bluetooth reachable' : ''}.` : 'No benchmark yet.'}{pres ? ` Now: ${pres.atPC ? 'at the PC' : 'away'} (${pres.reason}).` : ''}</small></span>
    <button type="button" class="btn sm press" disabled={calBusy} onclick={calibrate}>{calBusy ? 'Measuring…' : desk ? 'Measure again' : 'Take benchmark'}</button></div>
  {#if ag}
    <div class="row" id="s-n-questions"><Icon name="help" /><span class="grow">Questions from AI agents<small>{ag.questions === 'orbit' ? 'Orbit asks you every agent’s questions, even when Forge is installed.' : 'With Forge installed, agents ask through Forge. Orbit still sends their news and calls.'}</small></span>
      <select class="input sel" aria-label="Questions from AI agents" value={ag.questions} disabled={agBusy} onchange={(e) => { const q = (e.currentTarget as HTMLSelectElement).value as Questions; setAgent({ questions: q }, q === 'orbit' ? 'Orbit asks every question' : 'Questions go through Forge when installed'); }}>
        {#each QUESTIONS as q (q.id)}<option value={q.id}>{q.label}</option>{/each}
      </select></div>
    <div class="row" id="s-n-calls"><Icon name="call" /><span class="grow">Agents can call me<small>An agent can call your phones with a question, like an incoming call.</small><small>One call per question, a few per hour at most.</small></span>
      <button type="button" class="switch" role="switch" aria-checked={ag.calls} aria-label="Agents can call me" disabled={agBusy} onclick={() => ag && setAgent({ calls: !ag.calls }, ag.calls ? 'Agents can’t call you' : 'Agents can call you')}></button></div>
    <div class="row" id="s-n-priority" class:off={!ag.calls}><Icon name="alert" /><span class="grow">Ring through Silent<small>Agent calls ring at full volume through Silent, Do Not Disturb and Focus. Agents call only when it can’t wait.</small>{#if !ag.calls}<small>Turn on “Agents can call me” first.</small>{/if}</span>
      <button type="button" class="switch" role="switch" aria-checked={ag.calls && ag.priority} aria-label="Ring through Silent" disabled={agBusy || !ag.calls} onclick={() => ag && setAgent({ priority: !ag.priority }, ag.priority ? 'Agent calls respect Silent' : 'Agent calls ring through Silent')}></button></div>
    <div class="row" id="s-n-bypass" class:off={!ag.calls}><Icon name="bell" /><span class="grow">Alarm mode<small>Every agent call rings as an alarm. The agent can call again every 2 minutes until you answer.</small>{#if !ag.calls}<small>Turn on “Agents can call me” first.</small>{/if}</span>
      <button type="button" class="switch" role="switch" aria-checked={ag.calls && ag.bypass} aria-label="Alarm mode" disabled={agBusy || !ag.calls} onclick={() => ag && setAgent({ bypass: !ag.bypass }, ag.bypass ? 'Alarm mode off' : 'Alarm mode on')}></button></div>
    <div class="row" id="s-n-fullpage"><Icon name="app_window" /><span class="grow">Open alerts and calls over everything<small>An agent’s alert or call opens Orbit on top of your work.</small><small>Off (recommended): it shows on the island and as a notification. Questions always stay on the island.</small></span>
      <button type="button" class="switch" role="switch" aria-checked={ag.fullPage} aria-label="Open alerts and calls over everything" disabled={agBusy} onclick={() => ag && setAgent({ fullPage: !ag.fullPage }, ag.fullPage ? 'Alerts and calls stay on the island' : 'Alerts and calls open over everything')}></button></div>
  {/if}
</div>

{#if ag}
  <h3 class="label">Quiet time</h3>
  <div class="group">
    <!-- when agents stay quiet (docs/NOTES.md 6): messages wait in the Agent inbox -->
    <QuietRows quiet={ag.quiet} save={(quiet, msg) => setAgent({ quiet }, msg)} what="AI agents" hoursId="s-n-quiet" pauseId="s-n-pause" disabled={agBusy}
      hoursText={`Every day in these hours, agents show nothing and normal calls don’t ring.${ag.calls && ag.priority && ag.quietPriority ? ' Priority calls still ring.' : ''} Messages wait in the Agent inbox, and Orbit tells you once when the hours end.`}
      pauseText="The same, once: for an hour or until morning." />
    <div class="row" id="s-n-quiet-priority" class:off={!ag.calls || !ag.priority}><Icon name="alert" /><span class="grow">Priority calls get through quiet time<small>During quiet hours, a pause or gaming mode, agent calls still ring. Off: nothing rings until quiet time ends.</small>{#if !(ag.calls && ag.priority)}<small>Turn on “Ring through Silent” first.</small>{/if}</span>
      <button type="button" class="switch" role="switch" aria-checked={ag.calls && ag.priority && ag.quietPriority} aria-label="Priority calls get through quiet time" disabled={agBusy || !ag.calls || !ag.priority} onclick={() => ag && setAgent({ quietPriority: !ag.quietPriority }, ag.quietPriority ? 'Nothing rings in quiet time' : 'Agent calls ring in quiet time')}></button></div>
    <!-- gaming mode (docs/NOTES.md 6): agents stay quiet, only priority calls ring -->
    <div class="row" id="s-n-gaming"><Icon name="gamepad" /><span class="grow">Gaming mode<small>Agents show nothing and normal calls don’t ring. Messages wait in the Agent inbox. {ag.quietPriority && ag.priority ? 'Priority calls still ring.' : 'Nothing rings.'}</small>
      {#if ag.gaming.on && ag.gaming.until}<small>On until {hm(ag.gaming.until)}.</small>{:else if ag.gamingNow}<small>On now: a full-screen game is running.</small>{/if}</span>
      {#if ag.gaming.on}
        <button type="button" class="btn sm press" disabled={agBusy} onclick={() => setAgent({ gaming: { on: false } }, 'Gaming mode off')}>Turn off</button>
      {:else}
        <button type="button" class="btn sm press" disabled={agBusy} onclick={() => setAgent({ gaming: { on: true, hours: 3 } }, 'Gaming mode on for 3 hours')}>Turn on for 3 hours</button>
      {/if}</div>
    <div class="row" id="s-n-gaming-auto"><Icon name="app_window" /><span class="grow">Gaming mode during full-screen games<small>Turns on while a game or another app runs full screen on {host.here}, and off when it closes. Windows only.</small></span>
      <button type="button" class="switch" role="switch" aria-checked={ag.gaming.auto} aria-label="Gaming mode during full-screen games" disabled={agBusy} onclick={() => ag && setAgent({ gaming: { auto: !ag.gaming.auto } }, ag.gaming.auto ? 'Full-screen games don’t turn on gaming mode' : 'Full-screen games turn on gaming mode')}></button></div>
  </div>

  <h3 class="label">Muted agents</h3>
  <div class="group">
    <div class="row col" id="s-n-muted"><Icon name="mute" /><span class="grow">Muted agents<small>A muted agent’s messages go only to the Agent inbox. Nothing shows or rings on any device.</small></span>
      {#if muteNames.length}
        <ul class="ml" aria-label="Agents">
          {#each muteNames as n (n)}
            <li><span class="grow">{n}</span>
              <button type="button" class="switch" role="switch" aria-checked={isMuted(ag.muted, n)} aria-label={`Mute ${n}`} disabled={agBusy} onclick={() => mute(n)}></button></li>
          {/each}
        </ul>
      {:else}
        <small class="none">Agents that message you show up here.</small>
      {/if}
    </div>
  </div>
{/if}

<style>
  .label { padding: 14px 4px 2px; scroll-margin-top: 8px; }
  .label.first { padding-top: 2px; }
  .sel { width: auto; min-height: 32px; padding: 4px 8px; font-size: 13px; }
  .row.col { flex-wrap: wrap; }
  .row.off > .grow, .row.off > :global(svg) { opacity: .55; }
  .switch:disabled { opacity: .5; cursor: default; }
  .ml { flex: 1 1 100%; list-style: none; padding: 0; margin: 0; display: grid; gap: 2px; }
  .ml li { display: flex; align-items: center; gap: 10px; padding: 6px 0 6px 32px; font-size: 13px; }
  .ml .grow { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .none { flex: 1 1 100%; padding-left: 32px; color: var(--muted); }
</style>
