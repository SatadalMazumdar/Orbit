<!-- SPDX-License-Identifier: GPL-3.0-or-later -->
<script lang="ts">
  // Settings → Notes (docs/NOTES.md): where the vault lives, Google Drive, and sync with paired PCs (status per PC,
  // Sync now). How AI agents use it is in Settings → AI agents (AgentSettings.svelte).
  import { onMount } from 'svelte';
  import Icon from './Icon.svelte';
  import { fmtWhen, vault, vaultLive, type VaultInfo, type VaultSettings } from '../lib/notes.svelte';
  import { openSheet, toast } from '../lib/ui.svelte';

  let st = $state<VaultSettings | null>(null), info = $state<VaultInfo | null>(null), dir = $state(''), err = $state(''), busy = $state(false);
  async function load() {
    try { const [s, i] = await Promise.all([vault.settings(), vault.info()]); st = s; info = i; if (!dir || dir === st.dir) dir = s.dir || s.defaultDir; err = ''; }
    catch (e) { err = (e as Error).message; }
  }
  onMount(load);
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
      toast(`Notes moved to Google Drive · ${r.copied} copied${r.same ? `, ${r.same} already there` : ''}${r.conflicts ? `, ${r.conflicts} kept as conflict copies` : ''}`);
    } catch (e) { toast((e as Error).message, { error: true }); }
    finally { busy = false; }
  }
  const changed = $derived(!!st && dir.trim() !== '' && dir.trim() !== (st.dir || st.defaultDir));
</script>

{#if err}<p class="err" role="alert">{err}</p>{/if}
<div class="group">
  <div class="row"><Icon name="note" /><span class="grow">Notes<small>Markdown notes, files and databases in one folder. It works in Obsidian too.</small>{#if info}<small>{info.notes} notes · {info.files} files</small>{/if}</span>
    <button type="button" class="btn sm press" onclick={() => openSheet('notes')}>Open Notes</button></div>
  <div class="row col" id="s-n-dir"><span class="grow">Vault folder<small>A new folder starts a new vault. The old folder stays as it is. An existing Obsidian vault works too.</small></span>
    <div class="dir">
      <input class="input mono" bind:value={dir} placeholder={st?.defaultDir || ''} aria-label="Vault folder" spellcheck="false" />
      <button type="button" class="btn sm press" disabled={!changed || busy} onclick={() => put({ dir: dir.trim() }, 'Vault folder changed')}>Save</button>
      {#if st?.dir && st.dir !== st.defaultDir}<button type="button" class="btn sm ghost press" disabled={busy} onclick={() => put({ dir: '' }, 'Back to the default folder')}>Use default</button>{/if}
    </div>
  </div>
</div>

<h3 class="label">Google Drive</h3>
<div class="group" id="s-n-drive">
  {#if st?.inDrive}
    <div class="row"><Icon name="check" /><span class="grow">Stored in Google Drive<small>Drive backs up your notes and keeps their history. Claude, ChatGPT and Gemini can read them with a Google Drive connector.</small><small>On your other PCs, choose “Move to Google Drive” too, so they share this folder.</small></span></div>
  {:else if st?.drive}
    <div class="row"><Icon name="upload" /><span class="grow">Move to Google Drive<small>Copies your notes and files to <span class="mono">{st.drive}\Orbit Vault</span> and uses that folder from now on. Nothing there is overwritten, and this folder stays as a copy.</small><small>Drive backs them up, and Claude, ChatGPT or Gemini can read them with a Google Drive connector.</small></span>
      <button type="button" class="btn sm primary press" disabled={busy} onclick={toDrive}>{busy ? 'Copying…' : 'Move to Google Drive'}</button></div>
  {:else}
    <div class="row"><Icon name="upload" /><span class="grow">Google Drive<small>Keep your notes in Drive for backups, history and AI apps with a Drive connector.</small><small>Install Google Drive for desktop and sign in, then check again.</small></span>
      <button type="button" class="btn sm ghost press" disabled={busy} onclick={load}>Check again</button></div>
  {/if}
</div>

<h3 class="label">Sync</h3>
<div class="group">
  <div class="row" id="s-n-sync"><Icon name="swap" /><span class="grow">Sync with my PCs<small>Your other paired PCs keep the same notes and files. Phones read and write them through Orbit.</small><small>If two PCs change the same note, the newer change wins. The other is kept as a “conflict” copy.</small></span>
    <button type="button" class="switch" role="switch" aria-checked={!!st?.sync} aria-label="Sync with my PCs" disabled={!st || busy} onclick={() => st && put({ sync: !st.sync }, st.sync ? 'Notes sync off' : 'Notes sync on')}></button></div>
  {#if st?.sync}
    {#each info?.sync.peers || [] as p (p.id)}
      <div class="row"><Icon name="pc" /><span class="grow">{p.name}<small class:bad={!!p.lastError}>{p.shared ? 'Same Google Drive folder: Drive keeps it in sync' : p.lastError ? p.lastError : p.lastSync ? `Synced ${fmtWhen(typeof p.lastSync === 'number' ? p.lastSync : Date.parse(p.lastSync))}` : 'Not synced yet'}{p.pending ? ` · ${p.pending} to go` : ''}</small></span></div>
    {:else}
      <div class="row"><span class="grow"><small>No other PC to sync with yet. Pair a PC that runs Orbit in Settings → Pair a device.</small></span></div>
    {/each}
    <div class="row"><span class="grow"><small>Sync runs every 20 seconds and right after a change.</small></span><button type="button" class="btn sm press" disabled={busy} onclick={syncNow}>Sync now</button></div>
  {/if}
</div>

<style>
  .label { padding: 14px 4px 2px; scroll-margin-top: 8px; }
  .row.col { flex-wrap: wrap; }
  .dir { display: flex; gap: 6px; flex: 1 1 100%; flex-wrap: wrap; }
  .dir .input { flex: 1 1 240px; min-height: 34px; padding: 6px 10px; font-size: 12.5px; }
  .bad { color: var(--bad); }
  .switch:disabled { opacity: .5; cursor: default; }
</style>
