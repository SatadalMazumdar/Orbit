<!-- SPDX-License-Identifier: GPL-3.0-or-later -->
<script lang="ts">
  // Settings → Screenshots from phones (docs/PROTOCOL.md 29.2/29.3): a phone with "Send new screenshots to <PC>"
  // on sends each new screenshot here; this PC copies it to the clipboard and / or saves it in a folder (default
  // Pictures\Orbit Screenshots). GET|PUT /api/phone/screenshots; hidden when the agent doesn't have it.
  import { onMount } from 'svelte';
  import Icon from './Icon.svelte';
  import { api } from '../lib/api';
  import { absPath, isDefaultFolder, PC_SHOT_MAX_TARGETS, pcShotHint, pcShotPrefsOf, shotPrefsOf, type PcShotPrefs, type ShotPrefs } from '../lib/medialink';
  import { host } from '../lib/session.svelte';
  import { toast } from '../lib/ui.svelte';

  let st = $state<ShotPrefs | null>(null), folderIn = $state(''), editing = $state(false);
  onMount(() => { api('/api/phone/screenshots').then((r) => (st = shotPrefsOf(r))).catch(() => {}); });

  // This PC's own screenshots → your phones and PCs (PROTOCOL 31.1 / 31.4): GET|PUT /api/pc/screenshots; hidden on
  // older agents. Each device is a target on its own; the last one off turns it off.
  let pcs = $state<PcShotPrefs | null>(null);
  onMount(() => { api('/api/pc/screenshots').then((r) => (pcs = pcShotPrefsOf(r))).catch(() => {}); });
  async function putPc(patch: { on?: boolean; targets?: string[] }, msg: string) {
    const before = pcs;
    if (pcs) pcs = { ...pcs, ...patch, ...(patch.targets && !patch.targets.length ? { on: false } : {}) };
    try { pcs = pcShotPrefsOf(await api('/api/pc/screenshots', { method: 'PUT', body: patch })); toast(msg); }
    catch (e) { pcs = before; toast((e as Error).message, { error: true }); }
  }
  const devName = (id: string) => pcs?.devices.find((d) => d.id === id)?.name || 'your device';
  function togglePc() {
    if (!pcs) return;
    if (pcs.on) return putPc({ on: false }, 'Screenshots stay on this PC');
    const targets = pcs.targets.length ? pcs.targets : pcs.devices.slice(0, 1).map((d) => d.id);
    if (!targets.length) { toast('Pair a phone or PC first', { error: true }); return; }
    putPc({ on: true, targets }, targets.length === 1 ? `Screenshots go to ${devName(targets[0])}` : `Screenshots go to ${targets.length} devices`);
  }
  function toggleTarget(id: string) {
    if (!pcs) return;
    if (pcs.targets.includes(id)) {
      const targets = pcs.targets.filter((t) => t !== id);
      return putPc({ targets }, targets.length ? `Screenshots don’t go to ${devName(id)}` : 'Screenshots stay on this PC');
    }
    if (pcs.targets.length >= PC_SHOT_MAX_TARGETS) { toast(`At most ${PC_SHOT_MAX_TARGETS} devices`, { error: true }); return; }
    putPc({ on: true, targets: [...pcs.targets, id] }, `Screenshots go to ${devName(id)} too`);
  }

  async function put(patch: Partial<Pick<ShotPrefs, 'on' | 'clipboard' | 'save' | 'folder'>>, msg: string) {
    const before = st;
    if (st) st = { ...st, ...patch };
    try { st = shotPrefsOf(await api('/api/phone/screenshots', { method: 'PUT', body: patch })); toast(msg); return true; }
    catch (e) { st = before; toast((e as Error).message, { error: true }); return false; }
  }
  async function saveFolder(e: SubmitEvent) {
    e.preventDefault();
    const v = folderIn.trim();
    if (v && !absPath(v)) { toast('Enter a full folder path, like C:\\Users\\you\\Pictures\\Screenshots', { error: true }); return; }
    if (await put({ folder: v }, v ? 'Folder saved' : 'Back to the default folder')) editing = false;
  }
  const shown = $derived(st ? st.folder || st.defaultFolder : '');
</script>

{#if pcs}
  <h3 class="label" id="s-pcshots">Screenshots from {host.here}</h3>
  <div class="group">
    <div class="row"><Icon name="send" /><span class="grow">Send them to my devices<small>{pcShotHint(pcs)} go to the devices you pick.</small><small>Phones save them in Pictures/Orbit. PCs follow their own screenshot settings.</small></span>
      <button type="button" class="switch" role="switch" aria-checked={pcs.on} aria-label="Send this PC's screenshots to your devices" disabled={!pcs.devices.length} onclick={togglePc}></button></div>
    {#if !pcs.devices.length}
      <div class="row"><Icon name="qr" /><span class="grow"><small>Pair a phone or PC first to send screenshots to it.</small></span></div>
    {:else if pcs.on}
      {#each pcs.devices as d (d.id)}
        {@const on = pcs.targets.includes(d.id)}
        <div class="row"><Icon name={d.kind === 'pc' ? 'monitor' : 'phone'} /><span class="grow">{d.name}<small>{d.kind === 'pc' ? 'PC' : 'Phone'}</small></span>
          <button type="button" class="switch" role="switch" aria-checked={on} aria-label={`Send screenshots to ${d.name}`} onclick={() => toggleTarget(d.id)}></button></div>
        {#if on && d.status}
          <div class="row warn"><Icon name="bell" /><span class="grow">{d.status}<small>{d.kind === 'pc' ? `On ${d.name}, turn on “Screenshots from phones” in Orbit’s settings.` : 'On the phone, turn on “Receive PC screenshots” in Orbit.'}</small></span></div>
        {:else if on && d.error}
          <div class="row warn"><Icon name="bell" /><span class="grow">{d.error}</span></div>
        {/if}
      {/each}
    {/if}
  </div>
{/if}

{#if st}
  <h3 class="label" id="s-shots">Screenshots from phones</h3>
  <div class="group">
    <div class="row"><Icon name="image" /><span class="grow">Get screenshots from phones<small>Screenshots you take on a phone show up on {host.here} right away.</small><small>On the phone, turn on “Send new screenshots to {host.here}” in Orbit.</small></span>
      <button type="button" class="switch" role="switch" aria-checked={st.on} aria-label="Screenshots from phones" onclick={() => st && put({ on: !st.on }, st.on ? 'Screenshots from phones off' : 'Screenshots from phones on')}></button></div>
    {#if st.on}
      <div class="row"><Icon name="clipboard" /><span class="grow">Copy to the clipboard<small>Ready to paste right away.</small></span>
        <button type="button" class="switch" role="switch" aria-checked={st.clipboard} aria-label="Copy screenshots to the clipboard" onclick={() => st && put({ clipboard: !st.clipboard }, st.clipboard ? 'Screenshots aren’t copied' : 'Screenshots are copied')}></button></div>
      <div class="row"><Icon name="download" /><span class="grow">Save to a folder<small>Keeps each one in a folder on {host.here}.</small></span>
        <button type="button" class="switch" role="switch" aria-checked={st.save} aria-label="Save screenshots" onclick={() => st && put({ save: !st.save }, st.save ? 'Screenshots aren’t saved' : 'Screenshots are saved')}></button></div>
      {#if st.save}
        {#if editing}
          <form class="row" onsubmit={saveFolder}>
            <Icon name="folder" />
            <input class="input mono grow" bind:value={folderIn} placeholder={st.defaultFolder || 'C:\\Users\\you\\Pictures\\Orbit Screenshots'} aria-label="Screenshot folder" autocomplete="off" spellcheck="false" />
            <button class="btn sm primary press">Save</button>
            <button type="button" class="btn sm ghost press" onclick={() => (editing = false)}>Cancel</button>
          </form>
        {:else}
          <div class="row"><Icon name="folder" /><span class="grow">Folder<small class="mono path" title={shown}>{shown || 'The default folder'}{isDefaultFolder(st) ? ' (default)' : ''}</small></span>
            <button type="button" class="btn sm press" onclick={() => { folderIn = st?.folder || ''; editing = true; }}>Change</button>
            {#if !isDefaultFolder(st)}<button type="button" class="btn sm ghost press" onclick={() => put({ folder: '' }, 'Back to the default folder')}>Use default</button>{/if}
          </div>
        {/if}
      {/if}
    {/if}
  </div>
{/if}

<style>
  .label { padding: 14px 4px 2px; scroll-margin-top: 8px; }
  .row :global(.icon) { color: var(--muted); }
  .path { overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
  form .grow { flex: 1; min-width: 0; }
  .warn :global(.icon) { color: var(--warn, var(--muted)); }
</style>
