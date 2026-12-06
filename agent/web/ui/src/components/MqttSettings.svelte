<!-- SPDX-License-Identifier: GPL-3.0-or-later -->
<script lang="ts">
  // Settings → Home Assistant (docs/PROTOCOL.md 30): the MQTT bridge (off by default). Broker, user name, a
  // write-only password, an optional CA for mqtts://, "Allow power actions", status and Test connection.
  // This PC's dashboard only.
  import { onDestroy, onMount } from 'svelte';
  import Icon from './Icon.svelte';
  import { formError, formOf, getMqtt, getMqttStatus, isTls, patchOf, putMqtt, statusLine, testMqtt,
    plainWithPassword, type MqttForm, type MqttSettings, type MqttStatus } from '../lib/mqtt';
  import { host } from '../lib/session.svelte';
  import { toast } from '../lib/ui.svelte';

  let st = $state<MqttSettings | null>(null), stat = $state<MqttStatus | null>(null);
  let f = $state<MqttForm>({ url: '', username: '', password: '', clearPassword: false, ca: '' });
  let busy = $state(false), testing = $state(false), testMsg = $state(''), testOk = $state(false);
  let timer: ReturnType<typeof setInterval> | undefined;

  const loadStatus = () => getMqttStatus().then((v) => (stat = v)).catch(() => {});
  onMount(() => {
    getMqtt().then((v) => { st = v; f = formOf(v); }).catch(() => {});
    loadStatus();
    timer = setInterval(() => { if (st?.enabled && !document.hidden) loadStatus(); }, 3000);
  });
  onDestroy(() => clearInterval(timer));

  const err = $derived(st ? formError(f, st) : '');
  const dirty = $derived(!!st && Object.keys(patchOf(f, st)).length > 0);
  const line = $derived(statusLine(stat, st));
  const showCa = $derived(isTls(f.url) || !!f.ca.trim());

  async function save(extra: { enabled?: boolean; powerActions?: boolean } = {}, msg = 'Home Assistant settings saved') {
    if (!st) return;
    const patch = { ...patchOf(f, st), ...extra };
    if ((extra.enabled ?? st.enabled) && err) return toast(err, { error: true });
    busy = true;
    try {
      st = await putMqtt(patch);
      f = formOf(st);
      testMsg = '';
      toast(msg);
      setTimeout(loadStatus, 600);
    } catch (e) { toast((e as Error).message, { error: true }); } finally { busy = false; }
  }
  function submit(e: SubmitEvent) { e.preventDefault(); save(); }

  async function test() {
    if (!st) return;
    if (err) { testOk = false; testMsg = err; return; }
    testing = true; testMsg = '';
    try {
      const r = await testMqtt(patchOf(f, st));
      testOk = r.ok; testMsg = r.ok ? 'Connected. The broker accepted the user name and password.' : r.error || 'Couldn’t connect to the broker. Check the address and try again.';
    } catch (e) { testOk = false; testMsg = (e as Error).message; } finally { testing = false; }
  }
</script>

{#if st}
  <h3 class="label" id="s-ha">Home Assistant</h3>
  <div class="group">
    <div class="row"><Icon name="home" /><span class="grow">Home Assistant (MQTT)<small class:ok={line.tone === 'ok'} class:err={line.tone === 'err'}>{line.text}</small></span>
      <button type="button" class="switch" role="switch" aria-checked={st.enabled} aria-label="Home Assistant (MQTT)" disabled={busy}
        onclick={() => save({ enabled: !st!.enabled }, st!.enabled ? 'Home Assistant bridge off' : 'Home Assistant bridge on')}></button></div>
    <div class="row"><span class="grow"><small>Shows your devices in Home Assistant: online, battery and now playing. Adds buttons for {host.here}: lock, sleep, play/pause, next track, ring a phone and focus.</small><small>Uses your own MQTT broker, like the Mosquitto add-on. Nothing else leaves your network.</small></span></div>
    <form class="mf" onsubmit={submit}>
      <label><span>Broker</span><input class="input mono" bind:value={f.url} placeholder="mqtt://homeassistant.local:1883" autocomplete="off" spellcheck="false" maxlength="512" /></label>
      {#if plainWithPassword(f, st.set)}<small class="plain" role="note">mqtt:// sends the user name and password unencrypted. Use mqtts:// unless only your own network can reach the broker.</small>{/if}
      <label><span>User name</span><input class="input" bind:value={f.username} autocomplete="off" spellcheck="false" maxlength="256" /></label>
      <label><span>Password</span>
        <span class="pw">
          <input class="input" type="password" bind:value={f.password} disabled={f.clearPassword} maxlength="256" autocomplete="new-password"
            placeholder={f.clearPassword ? 'Will be forgotten' : st.set ? 'Saved · type to replace' : 'None'} />
          {#if st.set}<button type="button" class="btn sm ghost press" aria-pressed={f.clearPassword} onclick={() => { f.clearPassword = !f.clearPassword; f.password = ''; }}>{f.clearPassword ? 'Keep' : 'Forget'}</button>{/if}
        </span></label>
      {#if showCa}
        <label><span>CA certificate <small>(optional, PEM)</small></span>
          <textarea class="input mono" rows="3" bind:value={f.ca} spellcheck="false" placeholder="-----BEGIN CERTIFICATE----- for a broker with its own certificate. Leave empty to use the system’s trusted roots."></textarea></label>
      {/if}
      {#if dirty && err}<small class="err">{err}</small>{/if}
      {#if testMsg}<small class:ok={testOk} class:err={!testOk}>{testMsg}</small>{/if}
      <div class="bt">
        <button type="button" class="btn sm press" disabled={testing || busy} onclick={test}><Icon name="link" size={14} />{testing ? 'Testing…' : 'Test connection'}</button>
        <button class="btn sm primary press" disabled={busy || !dirty}>Save</button>
      </div>
    </form>
    <div class="row"><Icon name="power" /><span class="grow">Allow power actions from Home Assistant<small>Adds Shut down and Restart buttons for {host.here}. Anyone who can publish to your broker can press them.</small></span>
      <button type="button" class="switch" role="switch" aria-checked={st.powerActions} aria-label="Allow power actions from Home Assistant" disabled={busy}
        onclick={() => save({ powerActions: !st!.powerActions }, st!.powerActions ? 'Home Assistant power actions off' : 'Home Assistant can shut down and restart')}></button></div>
  </div>
{/if}

<style>
  .label { padding: 14px 4px 2px; scroll-margin-top: 8px; }
  .mf { display: grid; gap: 8px; padding: 10px 14px 12px; }
  .mf label { display: grid; gap: 4px; }
  .mf label > span:first-child { font-size: var(--fs-meta); color: var(--muted); }
  .pw { display: flex; gap: 6px; align-items: center; }
  .pw .input { flex: 1; min-width: 0; }
  .bt { display: flex; gap: 6px; justify-content: flex-end; }
  small.ok { color: var(--ok); }
  .plain { display: block; color: var(--warn); margin: -2px 0 6px; }
</style>
