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
    try { await clearClips(false); toast('History cleared · pinned clips kept'); } catch (e) { toast((e as Error).message, { error: true }); }
  }
</script>

<div class="group">
  <div class="row" id="s-clip-history"><Icon name="clipboard" /><span class="grow">Clipboard history<small>Keeps your last {st?.max || 50} clips from {host.here} and your devices. Passwords from password managers are never kept.</small><small>Open it with Ctrl+Shift+V, or Ctrl+K and type “clip”.</small></span>
    <button type="button" class="switch" role="switch" aria-checked={!!st?.on} aria-label="Clipboard history" disabled={!st} onclick={() => st && set({ history: !st.on }, st.on ? 'Clipboard history off · clips deleted' : 'Clipboard history on')}></button></div>
  {#if st?.on}
    <div class="row"><span class="grow"><small>{st.stored ? 'Saved encrypted for your account on this computer.' : 'Kept in memory only.'}</small></span>
      <button type="button" class="btn sm press" onclick={() => openSheet('clips')}>Open history</button>
      <button type="button" class="btn sm ghost press" onclick={clear}>Clear history</button></div>
  {/if}
  <div class="row" id="s-clip-images"><Icon name="image" /><span class="grow">Copied images<small>Images you copy go to your devices and stay in the history. Off: text only.</small><small>Up to 8 MB each. Bigger images are scaled down.</small></span>
    <button type="button" class="switch" role="switch" aria-checked={!!st?.images} aria-label="Copied images" disabled={!st} onclick={() => st && set({ images: !st.images }, st.images ? 'Copied images off · text only' : 'Copied images on')}></button></div>
  <div class="row" id="s-clip-codes"><Icon name="key" /><span class="grow">Show codes on the island<small>One-time codes from your phone’s texts and notifications show on the island, ready to copy. The clipboard clears 60 seconds later.</small><small>On the phone, turn on “Forward one-time codes” first.</small></span>
    <button type="button" class="switch" role="switch" aria-checked={!!st?.otpIsland} aria-label="Show codes on the island" disabled={!st} onclick={() => st && set({ otpIsland: !st.otpIsland }, st.otpIsland ? 'Codes stay off the island' : 'Codes show on the island')}></button></div>
</div>
