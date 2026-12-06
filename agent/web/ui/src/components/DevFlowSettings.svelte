<!-- SPDX-License-Identifier: GPL-3.0-or-later -->
<script lang="ts">
  // Settings → Developer (docs/PROTOCOL.md 28): the localhost ports other PCs may open here (none by default) and
  // the Downloads watch. This PC's dashboard only.
  import { onMount } from 'svelte';
  import Icon from './Icon.svelte';
  import { getDevFlow, parsePorts, putDevFlow, type DevFlowSettings } from '../lib/devflow.svelte';
  import { host } from '../lib/session.svelte';
  import { toast } from '../lib/ui.svelte';

  let st = $state<DevFlowSettings | null>(null), portIn = $state(''), busy = $state(false);
  onMount(() => { getDevFlow().then((v) => (st = v)).catch(() => {}); });

  async function save(patch: Partial<DevFlowSettings>, msg: string) {
    busy = true;
    try { st = await putDevFlow(patch); toast(msg); return true; } catch (e) { toast((e as Error).message, { error: true }); return false; } finally { busy = false; }
  }
  async function add(e: SubmitEvent) {
    e.preventDefault();
    const ps = parsePorts(portIn);
    if (!st || !ps?.length) return toast('Enter a port number from 1 to 65535', { error: true });
    if (await save({ bridgePorts: [...new Set([...st.bridgePorts, ...ps])] }, `Sharing localhost:${ps.join(', ')}`)) portIn = '';
  }
  const remove = (p: number) => st && save({ bridgePorts: st.bridgePorts.filter((x) => x !== p) }, `Stopped sharing localhost:${p}`);
</script>

{#if st}
  <h3 class="label" id="s-dev">Developer</h3>
  <div class="group">
    <div class="row"><Icon name="globe" /><span class="grow">Share local ports<small>Your other PCs can open these localhost ports on {host.here}, like a dev server. They ask first, and nothing else is reachable.</small></span></div>
    {#each st.bridgePorts as p (p)}
      <div class="row"><span class="grow mono">localhost:{p}</span>
        <button type="button" class="ib press" aria-label={`Stop sharing localhost:${p}`} disabled={busy} onclick={() => remove(p)}><Icon name="close" size={16} /></button></div>
    {/each}
    <form class="row" onsubmit={add}>
      <input class="input mono grow" bind:value={portIn} inputmode="numeric" maxlength="40" placeholder="Port, e.g. 3000" aria-label="Port to share" autocomplete="off" />
      <button class="btn sm press" disabled={busy || !portIn.trim()}><Icon name="plus" size={14} />Share</button>
    </form>
    <div class="row" id="s-dev-downloads"><Icon name="upload" /><span class="grow">Tell my phones when a download finishes<small>Watches your Downloads folder for downloads that take 30 seconds or more.</small></span>
      <button type="button" class="switch" role="switch" aria-checked={st.watchDownloads} aria-label="Tell my phones when a download finishes" disabled={busy}
        onclick={() => save({ watchDownloads: !st!.watchDownloads }, st!.watchDownloads ? 'Download alerts off' : 'Download alerts on')}></button></div>
  </div>
{/if}

<style>
  .label { padding: 14px 4px 2px; scroll-margin-top: 8px; }
  form .input { flex: 1; min-width: 0; }
</style>
