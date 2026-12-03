<!-- SPDX-License-Identifier: GPL-3.0-or-later -->
<script lang="ts">
  // Settings → Clipboard (docs/PROTOCOL.md 27): "Clipboard history" (default on; off forgets every clip),
  // "Clear history", "Images" (PROTOCOL 41: copied images in clipboard sync and history) and "Show codes on the
  // island" for one-time codes your phones forward.
  import { onMount } from 'svelte';
  import Icon from './Icon.svelte';
  import { clearClips, fetchClips, setClipSettings, type Clips } from '../lib/clips';
  import { host } from '../lib/session.svelte';
  import { openSheet, toast } from '../lib/ui.svelte';

  let st = $state<Clips | null>(null);
  onMount(() => { fetchClips('').then((r) => (st = r)).catch(() => {}); });

  async function set(patch: { history?: boolean; otpIsland?: boolean; images?: boolean }, msg: string) {
    const before = st;
    if (st) st = { ...st, ...(patch.history != null ? { on: patch.history } : {}), ...(patch.otpIsland != null ? { otpIsland: patch.otpIsland } : {}),
      ...(patch.images != null ? { images: patch.images } : {}) };
    try { await setClipSettings(patch); toast(msg); } catch (e) { st = before; toast((e as Error).message, { error: true }); }
  }
  async function clear() {
    try { await clearClips(false); toast('Clipboard history cleared · pinned clips kept'); } catch (e) { toast((e as Error).message, { error: true }); }
  }
</script>

<div class="group">
  <div class="row"><Icon name="clipboard" /><span class="grow">Clipboard history<small>Your last {st?.max || 50} clips from {host.here} and your devices. Ctrl+K, then “clip” or Ctrl+Shift+V. Passwords from password managers are never kept.</small></span>
    <button type="button" class="switch" role="switch" aria-checked={!!st?.on} aria-label="Clipboard history" disabled={!st} onclick={() => st && set({ history: !st.on }, st.on ? 'Clipboard history off · forgotten' : 'Clipboard history on')}></button></div>
  {#if st?.on}
    <div class="row"><span class="grow"><small>{st.stored ? 'Kept encrypted for your account on this computer.' : 'Kept in memory only.'}</small></span>
      <button type="button" class="btn sm press" onclick={() => openSheet('clips')}>Open</button>
      <button type="button" class="btn sm ghost press" onclick={clear}>Clear history</button></div>
  {/if}
  <div class="row"><Icon name="image" /><span class="grow">Images<small>Copied images (screenshots, “Copy image”) go to your devices with clipboard sync and stay in the history, at most 8 MB each (bigger ones are scaled down). Off: text only.</small></span>
    <button type="button" class="switch" role="switch" aria-checked={!!st?.images} aria-label="Images" disabled={!st} onclick={() => st && set({ images: !st.images }, st.images ? 'Images off · text only' : 'Images on')}></button></div>
  <div class="row"><Icon name="key" /><span class="grow">Show codes on the island<small>A one-time code in a phone’s SMS or notification shows on the island with Copy; the clipboard is emptied 60 s later. Needs “Forward one-time codes” on the phone (off by default).</small></span>
    <button type="button" class="switch" role="switch" aria-checked={!!st?.otpIsland} aria-label="Show codes on the island" disabled={!st} onclick={() => st && set({ otpIsland: !st.otpIsland }, st.otpIsland ? 'Codes stay off the island' : 'Codes show on the island')}></button></div>
</div>
