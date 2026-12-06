<!-- SPDX-License-Identifier: GPL-3.0-or-later -->
<script lang="ts">
  // Home header: this PC, how many devices are online, search, notifications, help (Quick start / What's new /
  // Tour), settings. Under it, a slim line while Orbit is paused (with Resume) or Privacy mode is on.
  import { onMount } from 'svelte';
  import Icon from './Icon.svelte';
  import Menu from './Menu.svelte';
  import { onlineCount } from '../lib/core';
  import { isSelf, nameOf } from '../lib/devices';
  import { host } from '../lib/session.svelte';
  import { conn, devices, mods, selfId, unread } from '../lib/store.svelte';
  import { agents, waitingCount } from '../lib/agentmsg.svelte'; // docs/NOTES.md 6
  import { openGuide, openSheet, ui } from '../lib/ui.svelte';
  import { clock, privacyLine } from '../lib/privacy';
  import { loadPrivacy, priv, resume } from '../lib/privacy.svelte'; // Privacy mode and Pause Orbit

  onMount(() => { loadPrivacy(); });

  const self = $derived(devices().find((d) => isSelf(d, selfId())));
  const n = $derived(onlineCount(devices(), selfId()));
  const bell = $derived(unread());
  const asks = $derived(waitingCount(agents.list, agents.now)), inbox = $derived(agents.unread);
  const palKey = $derived(host.mac ? '⌘K' : 'Ctrl+K');
  let helpBtn = $state<HTMLElement>(), help = $state(false);
  const helpItems = [
    { label: 'Quick start', icon: 'list_checks', run: () => openGuide('start') },
    { label: 'What’s new', icon: 'sparkles', run: () => openGuide('new') },
    { label: 'What can Orbit do?', icon: 'play', run: () => openGuide('tour') },
  ];
</script>

<header class="hd">
  <span class="logo"><Icon name="orbit" size={20} /></span>
  <div class="ttl">
    <h1>{self ? nameOf(self) : 'Orbit'}</h1>
    <p class="sub">
      {#if conn.loaded}
        <span class="dot" class:poll={conn.mode !== 'stream'}></span>{n.on} of {n.all} online
        {#if conn.mode === 'poll'}<span class="sr">, reconnecting to live updates</span>{/if}
      {:else}<span class="sk"></span>{/if}
    </p>
  </div>
  <button type="button" class="ib press" onclick={() => openSheet('notes')} aria-label="Notes" title="Notes"><Icon name="note" /></button>
  <button type="button" class="ib press" onclick={() => { ui.paletteInit = ''; ui.palette = true; }} aria-label={`Search and run (${palKey})`} title={`Search and run · ${palKey}`} aria-keyshortcuts={host.mac ? 'Meta+K' : 'Control+K'}>
    <Icon name="search" />
  </button>
  {#if agents.list.length}
    <button type="button" class="ib press" class:ask={asks > 0} onclick={() => (agents.inbox = !agents.inbox)} aria-expanded={agents.inbox} title="Agent inbox"
      aria-label={`Agent inbox${inbox ? `, ${inbox} unread` : ''}${asks ? `, ${asks} waiting for your answer` : ''}`}>
      <Icon name="sparkles" />{#if inbox}<span class="cnt">{inbox > 9 ? '9+' : inbox}</span>{:else if asks}<span class="cnt wait" aria-hidden="true">?</span>{/if}
    </button>
  {/if}
  {#if mods().notifications}
    <button type="button" class="ib press" onclick={() => (ui.notifs = !ui.notifs)} aria-label={bell ? `Notifications, ${bell} unread` : 'Notifications'} aria-expanded={ui.notifs} title="Notifications · N">
      <Icon name="bell" />{#if bell}<span class="cnt">{bell > 9 ? '9+' : bell}</span>{/if}
    </button>
  {/if}
  <button type="button" class="ib press" bind:this={helpBtn} onclick={() => (help = !help)} aria-label="Help" title="Help" aria-haspopup="menu" aria-expanded={help}><Icon name="help" /></button>
  <button type="button" class="ib press" onclick={() => openSheet('settings')} aria-label="Settings" title="Settings"><Icon name="settings" /></button>
</header>
{#if help && helpBtn}<Menu anchor={helpBtn} items={helpItems} onclose={() => (help = false)} />{/if}
{#if priv.v?.paused}
  {@const until = clock(priv.v.pausedUntil)}
  <p class="banner pz" role="status"><Icon name="pause" size={14} /><span class="grow">Orbit is paused{until ? ` until ${until}` : ''}</span>
    <button type="button" class="link" disabled={priv.busy} onclick={resume}>Resume</button></p>
{:else if priv.v?.on}
  <button type="button" class="chip press" onclick={() => openSheet('settings', 'privacy')} title="Privacy mode settings"><Icon name="hide" size={13} />Privacy mode {privacyLine(priv.v).replace(/^On/, 'on')}</button>
{/if}
{#if conn.error && conn.mode !== 'stream'}
  <p class="banner" role="status"><Icon name="wifi_off" size={14} />{conn.error}</p>
{/if}

<style>
  .hd { display: flex; align-items: center; gap: 4px; padding: 14px 0 10px; }
  .logo { display: grid; place-items: center; width: 34px; height: 34px; border-radius: 11px; background: var(--surface); color: var(--live); margin-right: 8px; flex: none; }
  .ttl { flex: 1; min-width: 0; }
  h1 { font-size: 17px; font-weight: 600; letter-spacing: -.01em; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .sub { display: flex; align-items: center; gap: 6px; color: var(--muted); font-size: var(--fs-meta); height: 17px; }
  .dot { width: 6px; height: 6px; border-radius: 50%; background: var(--live); box-shadow: 0 0 0 3px color-mix(in srgb, var(--live) 18%, transparent); }
  .dot.poll { background: var(--warn); box-shadow: none; }
  .sk { width: 80px; height: 10px; border-radius: 4px; background: var(--surface); }
  .cnt {
    position: absolute; top: 4px; right: 3px; min-width: 16px; height: 16px; padding: 0 4px; border-radius: 999px; background: var(--live);
    color: var(--accent-text); font-size: 10px; font-weight: 600; line-height: 16px; text-align: center; animation: pop var(--dur-bouncy) var(--ease-bouncy);
  }
  @keyframes pop { from { transform: scale(0); } }
  .cnt.wait { background: var(--warn); }
  .ask { color: var(--text); }
  .pz { color: var(--text); background: var(--surface); }
  .pz :global(.icon) { color: var(--muted); }
  .grow { flex: 1; min-width: 0; }
  .link { color: var(--live); font-weight: 500; }
  .link:hover { text-decoration: underline; }
  .chip { display: inline-flex; align-items: center; gap: 6px; padding: 3px 10px; margin: 0 0 8px; border-radius: 999px; font-size: 12px; color: var(--muted); background: var(--surface); }
  .chip:hover { color: var(--text); }
  .banner { display: flex; align-items: center; gap: 8px; padding: 8px 12px; margin-bottom: 8px; border-radius: 12px; font-size: 13px; color: var(--warn); background: color-mix(in srgb, var(--warn) 10%, var(--surface)); }
</style>
