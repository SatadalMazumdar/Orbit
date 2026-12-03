<!-- SPDX-License-Identifier: GPL-3.0-or-later -->
<script lang="ts">
  // One setup row (docs/ONBOARDING.md 1): status icon (ok check, warn amber, bad red, unknown grey, checking
  // spinner), title, one line of detail, "optional", and its Fix button. The error of a failed fix shows under it.
  import Icon from '../Icon.svelte';
  import type { CheckState } from '../../lib/setup';

  let { state, title, detail = '', optional = false, fix = '', busy = false, error = '', onfix }: {
    state: CheckState | 'checking'; title: string; detail?: string; optional?: boolean;
    fix?: string; busy?: boolean; error?: string; onfix?: () => void;
  } = $props();
  const shown = $derived(busy ? 'checking' : state);
  const word: Record<string, string> = { ok: 'ready', warn: 'needs a look', bad: 'not ready', unknown: 'unknown', checking: 'checking' };
</script>

<div class="cr" data-state={shown}>
  <span class="st" title={word[shown]}>
    {#if shown === 'checking'}<span class="spin"></span>
    {:else if shown === 'ok'}<Icon name="check" size={13} stroke={3} />
    {:else if shown === 'bad'}<Icon name="close" size={13} stroke={3} />
    {:else if shown === 'warn'}<b aria-hidden="true">!</b>
    {:else}<b aria-hidden="true">?</b>{/if}
    <span class="sr">{word[shown]}</span>
  </span>
  <span class="grow">
    <span class="t">{title}{#if optional}<span class="opt">optional</span>{/if}</span>
    {#if detail}<small>{detail}</small>{/if}
    {#if error}<small class="err" role="alert">{error}</small>{/if}
  </span>
  {#if fix && state !== 'ok'}
    <button type="button" class="btn sm press" class:primary={state === 'bad' && !optional} onclick={() => onfix?.()} disabled={busy}>{fix}</button>
  {/if}
</div>

<style>
  .cr { display: flex; align-items: center; gap: 12px; padding: 11px 14px; min-height: 52px; text-align: left; }
  .cr + :global(.cr) { border-top: 1px solid var(--line); }
  .st {
    display: grid; place-items: center; width: 22px; height: 22px; border-radius: 50%; flex: none; font-size: 13px; line-height: 1;
    background: color-mix(in srgb, var(--offline) 30%, transparent); color: var(--muted);
    transition: background-color var(--dur-smooth) var(--ease-smooth), color var(--dur-smooth) var(--ease-smooth);
  }
  .st b { font-weight: 700; }
  .st .spin { width: 13px; height: 13px; color: var(--muted); }
  [data-state='ok'] .st { background: var(--ok); color: var(--accent-text); animation: pop var(--dur-bouncy) var(--ease-bouncy); }
  [data-state='warn'] .st { background: color-mix(in srgb, var(--warn) 22%, transparent); color: var(--warn); }
  [data-state='bad'] .st { background: color-mix(in srgb, var(--bad) 22%, transparent); color: var(--bad); }
  [data-state='checking'] .st { background: transparent; }
  .grow { flex: 1; min-width: 0; display: grid; gap: 1px; }
  .t { font-weight: 500; display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
  small { color: var(--muted); font-size: var(--fs-meta); line-height: 1.4; overflow-wrap: anywhere; }
  small.err { color: var(--bad); }
  .opt { font-size: 11px; font-weight: 500; padding: 1px 7px; border-radius: 999px; background: var(--raised); color: var(--muted); }
  @keyframes pop { from { transform: scale(.5); } }
</style>
