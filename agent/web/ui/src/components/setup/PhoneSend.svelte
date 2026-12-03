<!-- SPDX-License-Identifier: GPL-3.0-or-later -->
<script lang="ts">
  // "Send to my phone" (docs/ONBOARDING.md 3): the tailnet's phones, each with Send — the phone then asks
  // "Pair with <PC>?". The list refreshes every 5 s while it shows (phones come online, get paired).
  import { onMount } from 'svelte';
  import Icon from '../Icon.svelte';
  import { offerPair, phoneOS, tailnetPhones, type TailnetPhone } from '../../lib/setup';
  import { host } from '../../lib/session.svelte';

  let phones = $state<TailnetPhone[] | null>(null), err = $state('');
  let sent = $state<Record<string, { s: 'sending' | 'sent' | 'error'; msg?: string }>>({});

  async function load() {
    try { phones = await tailnetPhones(); err = ''; } catch (e) { err = (e as Error).message; phones ??= []; }
  }
  async function send(p: TailnetPhone) {
    sent[p.ip] = { s: 'sending' };
    try { await offerPair(p.ip); sent[p.ip] = { s: 'sent' }; } catch (e) { sent[p.ip] = { s: 'error', msg: (e as Error).message }; }
  }
  onMount(() => {
    load();
    const t = setInterval(load, 5000);
    return () => clearInterval(t);
  });
</script>

<div class="ps">
  {#if phones === null}
    <p class="hint center"><span class="spin"></span>Looking for phones on your tailnet…</p>
  {:else if !phones.length}
    <p class="hint center">{err || `No phones on your tailnet yet. Install Tailscale on your phone and sign in with the same account as ${host.here}.`}</p>
  {:else}
    <ul>
      {#each phones as p (p.ip)}
        {@const s = sent[p.ip]}
        <li>
          <span class="ic"><Icon name="phone" size={18} /><i class="dot" class:on={p.online} title={p.online ? 'online' : 'offline'}></i></span>
          <span class="grow">
            <span class="n">{p.name}{#if p.paired}<span class="tag">paired</span>{/if}</span>
            <small>
              {#if s?.s === 'sent'}<span class="ok">Check your phone</span>
              {:else if s?.s === 'error'}<span class="err">{s.msg}</span>
              {:else}{[phoneOS(p.os), p.online ? 'online' : 'offline'].filter(Boolean).join(' · ')}{/if}
            </small>
          </span>
          <button type="button" class="btn sm press" class:primary={!p.paired} onclick={() => send(p)} disabled={s?.s === 'sending' || !p.online}>
            {#if s?.s === 'sending'}<span class="spin"></span>Sending…{:else}<Icon name="send" size={14} />{s?.s === 'sent' ? 'Again' : 'Send'}{/if}
          </button>
        </li>
      {/each}
    </ul>
    {#if err}<p class="err">{err}</p>{/if}
  {/if}
</div>

<style>
  .ps { display: grid; gap: 8px; }
  .center { display: flex; align-items: center; justify-content: center; gap: 8px; padding: 18px 8px; text-align: center; }
  ul { list-style: none; padding: 0; display: grid; }
  li { display: flex; align-items: center; gap: 12px; padding: 10px 4px; text-align: left; }
  li + li { border-top: 1px solid var(--line); }
  .ic { position: relative; display: grid; place-items: center; width: 34px; height: 34px; border-radius: 11px; background: var(--raised); color: var(--muted); flex: none; }
  .dot { position: absolute; right: -2px; bottom: -2px; width: 10px; height: 10px; border-radius: 50%; background: var(--offline); border: 2px solid var(--surface); }
  .dot.on { background: var(--live); }
  .grow { flex: 1; min-width: 0; display: grid; gap: 1px; }
  .n { font-weight: 500; display: flex; align-items: center; gap: 8px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .tag { font-size: 11px; font-weight: 500; padding: 1px 7px; border-radius: 999px; background: color-mix(in srgb, var(--live) 18%, transparent); color: var(--live); }
  small { color: var(--muted); font-size: var(--fs-meta); }
  .ok { color: var(--live); font-weight: 500; }
</style>
