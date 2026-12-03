<!-- SPDX-License-Identifier: GPL-3.0-or-later -->
<script lang="ts">
  // Pair a device (PROTOCOL 19.2): a one-time code + QR for 5 minutes. The phone scans it (Orbit → Add → Scan QR);
  // another PC types the code. While it shows, the paired list is watched and the new device celebrated.
  import { onMount } from 'svelte';
  import { scale } from 'svelte/transition';
  import Icon from './Icon.svelte';
  import { api, post, type ApiError } from '../lib/api';
  import { countdown } from '../lib/core';
  import { loadPaired, pairedState } from '../lib/paired.svelte';
  import { host } from '../lib/session.svelte';
  import { loadDevices } from '../lib/store.svelte';
  import { reduced, toast } from '../lib/ui.svelte';

  let { auto = false, onpaired }: { auto?: boolean; onpaired?: (name: string) => void } = $props();

  let code = $state<{ display: string; qr?: string; expiresAt: string } | null>(null);
  let err = $state(''), busy = $state(false), left = $state(0), total = $state(300), done = $state('');
  let tick = 0, poll = 0, seen = new Set<string>();

  async function make() {
    busy = true;
    err = '';
    done = '';
    try {
      await loadPaired();
      seen = new Set((pairedState.list || []).map((p) => p.id));
      code = await post('/api/pair/code', {});
      total = Math.max(1, (Date.parse(code!.expiresAt) - Date.now()) / 1000);
      run();
    } catch (e) {
      code = null;
      err = (e as ApiError).status === 503 ? `Tailscale isn’t connected on ${host.here}. Connect it, then try again.` : (e as Error).message;
    }
    busy = false;
  }
  function run() {
    clearInterval(tick);
    clearTimeout(poll);
    const step = () => {
      left = code ? (Date.parse(code.expiresAt) - Date.now()) / 1000 : 0;
      if (left <= 0) clearInterval(tick);
    };
    step();
    tick = window.setInterval(step, 1000);
    const watch = async () => {
      if (!code || left <= 0) return;
      const list = await loadPaired();
      const fresh = list.find((p) => !seen.has(p.id));
      if (fresh) {
        code = null;
        done = fresh.name;
        toast(`${fresh.name} paired`);
        loadDevices(true);
        onpaired?.(fresh.name);
        return;
      }
      poll = window.setTimeout(watch, 2000);
    };
    poll = window.setTimeout(watch, 2000);
  }
  function cancel() {
    code = null;
    clearInterval(tick);
    clearTimeout(poll);
    api('/api/pair/code', { method: 'DELETE' }).catch(() => {});
  }
  onMount(() => {
    if (auto) make();
    return () => { clearInterval(tick); clearTimeout(poll); };
  });
  const qrOk = (s?: string) => !!s && /^data:image\/png;base64,[A-Za-z0-9+/=]+$/.test(s);
</script>

<div class="pc">
  {#if done}
    <div class="ok" in:scale={{ start: 0.8, duration: reduced() ? 0 : 320 }}>
      <span class="badge"><Icon name="check" size={22} stroke={3} /></span>
      <p><b>{done}</b> is paired.</p>
      <button type="button" class="btn sm press" onclick={make}>Pair another</button>
    </div>
  {:else if code && left > 0}
    <div class="code" in:scale={{ start: 0.94, duration: reduced() ? 0 : 260 }}>
      {#if qrOk(code.qr)}<img class="qr" src={code.qr} alt={`Pairing QR code for ${code.display}`} width="200" height="200" />{/if}
      <p class="mono big" aria-label={`Pairing code ${code.display.split('').join(' ')}`}>{code.display}</p>
      <div class="ttl" aria-hidden="true"><i style:--f={Math.max(0, Math.min(1, left / Math.max(total, 300)))}></i></div>
      <p class="hint">Expires in {countdown(left)} · works once</p>
      <p class="hint">Phone: Orbit → <b>Add</b> → <b>Scan QR</b>. Another PC: Orbit → Settings → Pair a device → type the code.</p>
      <button type="button" class="btn sm press" onclick={cancel}><Icon name="close" size={14} />Cancel</button>
    </div>
  {:else}
    <div class="start">
      <span class="qi"><Icon name="qr" size={26} /></span>
      <p class="hint">{code ? 'The code expired. Codes work for 5 minutes and only once.' : 'Show a one-time code, then scan it with Orbit on your phone or type it on another PC.'}</p>
      {#if err}<p class="err" role="alert">{err}</p>{/if}
      <button type="button" class="btn primary press" onclick={make} disabled={busy}>{#if busy}<span class="spin"></span>{:else}<Icon name="qr" size={16} />{/if}{code ? 'New code' : 'Show pairing code'}</button>
    </div>
  {/if}
</div>

<style>
  .pc { padding: 16px; display: grid; justify-items: center; text-align: center; }
  .code, .start, .ok { display: grid; justify-items: center; gap: 10px; }
  .qr { border-radius: 16px; background: #fff; padding: 10px; image-rendering: pixelated; }
  .big { font-size: 26px; letter-spacing: .12em; font-weight: 600; }
  .ttl { width: 200px; height: 4px; border-radius: 2px; background: var(--line); overflow: hidden; }
  .ttl i { display: block; height: 100%; background: var(--live); transform-origin: left; transform: scaleX(var(--f)); transition: transform 1s linear; }
  .qi { display: grid; place-items: center; width: 56px; height: 56px; border-radius: 18px; background: var(--raised); color: var(--live); }
  .badge { display: grid; place-items: center; width: 52px; height: 52px; border-radius: 50%; background: var(--live); color: var(--accent-text); }
</style>
