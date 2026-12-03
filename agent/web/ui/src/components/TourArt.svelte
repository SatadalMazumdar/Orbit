<!-- SPDX-License-Identifier: GPL-3.0-or-later -->
<script lang="ts">
  // The Tour's animated illustrations: one SVG per scene (keyed by its id in shared/tour.json), drawn with the design
  // tokens (light and dark), animated with CSS transforms / opacity on one loop of --T (the scene length, so a paused
  // scene keeps looping smoothly). Classes and keyframes are prefixed with the scene id (.s3-win, .focus-sw).
  // still = reduced motion: no animation, every element rests on its base style — the scene's key frame.
  // The last scene ("wall", any index past the drawn ones) is the feature wall: HTML chips (TOUR_FEATURES), readable text.
  import Icon from './Icon.svelte';
  import { TOUR_FEATURES, TOUR_IDS, TOUR_SCENES } from '../lib/guide';

  let { scene, still = false, mod = 'Ctrl' }: { scene: number; still?: boolean; mod?: string } = $props();
  const modKey = $derived(mod === '⌘' ? '⌘K' : `${mod} K`);
  // each scene is drawn by its id (shared/tour.json); the last one, or any index past it, is the wall
  const id = $derived(TOUR_IDS[scene] ?? '');
  const wall = $derived(scene >= TOUR_SCENES - 1);
  // a tick inside a check circle of radius r (the scene 1 tick, scaled)
  const tick = (cx: number, cy: number, r: number) => {
    const f = r / 7;
    return `M${cx - 3.2 * f} ${cy + 0.2 * f} l${2.2 * f} ${2.2 * f} l${4.2 * f} ${-4.6 * f}`;
  };
  const MOON = 'M12 3a6 6 0 0 0 9 9 9 9 0 1 1-9-9Z';
  const TORCH = 'M18 6c0 2-2 2-2 4v10a2 2 0 0 1-2 2h-4a2 2 0 0 1-2-2V10c0-2-2-2-2-4V2h12z M6 6h12 M12 12v.01';
</script>

<!-- a lucide glyph placed in scene coordinates (colour: the wrapper's `color`) -->
{#snippet ico(name: string, x: number, y: number, s: number)}
  <g transform={`translate(${x} ${y})`}><Icon {name} size={s} /></g>
{/snippet}
<!-- a filled moon / an outlined torch, s units wide, top-left at x, y -->
{#snippet moon(x: number, y: number, s: number)}
  <svg {x} {y} width={s} height={s} viewBox="0 0 24 24"><path class="moonp" d={MOON} /></svg>
{/snippet}
{#snippet torch(x: number, y: number, s: number)}
  <svg {x} {y} width={s} height={s} viewBox="0 0 24 24"><path class="glyp" d={TORCH} /></svg>
{/snippet}
<!-- a quick-settings glyph: 0 quiet (moon), 1 torch, 2 silent -->
{#snippet qs(k: number, x: number, y: number)}
  {#if k === 0}{@render ico('moon', x, y, 12)}{:else if k === 1}{@render torch(x, y, 12)}{:else}{@render ico('mute', x, y, 12)}{/if}
{/snippet}
<!-- a check badge -->
{#snippet check(cx: number, cy: number, r: number)}
  <g><circle class="okbg" {cx} {cy} {r} /><path class="tick" d={tick(cx, cy, r)} /></g>
{/snippet}

<!-- the mirrored phone screen, 52 × 100 units from the transform's origin: home-screen icons, then a chat app that
     opens from the tapped icon, a typed line and the sent bubble. side: pc | ph (the phone follows a beat later) -->
{#snippet pmscreen(side: string)}
  <rect class="scr" x="0" y="0" width="52" height="100" rx="7" />
  <rect class="ln f" x="5" y="4" width="12" height="2.5" rx="1.25" /><rect class="ln f" x="38" y="4" width="9" height="2.5" rx="1.25" />
  {#each [0, 1, 2] as r (r)}
    {#each [0, 1, 2] as c (c)}<rect class="pm-ic i{(r + c) % 3}" x={5 + c * 16} y={12 + r * 16} width="11" height="11" rx="3" />{/each}
  {/each}
  <rect class="ln f" x="14" y="90" width="24" height="3" rx="1.5" />
  <g class="phone_mirror-open {side}">
    <rect class="pm-bg" x="0" y="0" width="52" height="100" rx="7" />
    <rect class="tbar" x="0" y="0" width="52" height="14" rx="7" /><rect class="tbar" x="0" y="7" width="52" height="7" />
    <circle class="soft" cx="8" cy="7" r="4" /><rect class="ln" x="15" y="5.5" width="20" height="3" rx="1.5" />
    <rect class="ncard" x="4" y="20" width="32" height="11" rx="5.5" /><rect class="ln" x="8" y="24" width="22" height="3" rx="1.5" />
    <rect class="ncard" x="4" y="35" width="24" height="11" rx="5.5" /><rect class="ln" x="8" y="39" width="14" height="3" rx="1.5" />
    <g class="phone_mirror-out {side}">
      <rect class="bubble" x="18" y="52" width="30" height="11" rx="5.5" /><rect class="ln hi" x="22" y="56" width="20" height="3" rx="1.5" />
    </g>
    <rect class="rowbg" x="4" y="84" width="44" height="11" rx="5.5" />
    <rect class="ln hi phone_mirror-ty {side}" x="8" y="88" width="26" height="3" rx="1.5" />
  </g>
  <circle class="tap phone_mirror-tap {side}" cx="26.5" cy="17.5" r="6" />
{/snippet}
<!-- a little camera view (sky, sun, hills) filling x, y, w, h; pan: it drifts like live video -->
{#snippet feed(x: number, y: number, w: number, h: number, pan: boolean)}
  <svg {x} {y} width={w} height={h} viewBox="0 0 60 60" preserveAspectRatio="xMidYMid slice">
    <g class:camera-pan={pan}>
      <rect class="cam-sky" x="-12" y="-4" width="86" height="68" />
      <circle class="cam-sun" cx="44" cy="15" r="6" />
      <path class="cam-mt" d="M-12 60 L6 32 L16 40 L30 20 L50 44 L60 36 L74 60 Z" />
      <path class="cam-hill" d="M-12 60 Q 14 44 34 52 T 74 48 V64 H-12 Z" />
    </g>
  </svg>
{/snippet}

<div class="art" class:still class:wallart={wall} aria-hidden={wall ? undefined : 'true'}>
  <svg class="orbit" viewBox="0 0 100 100" preserveAspectRatio="xMidYMid slice" aria-hidden="true">
    <circle class="o1" cx="50" cy="50" r="46" /><circle class="o2" cx="50" cy="50" r="30" />
    <g class="sat"><circle cx="50" cy="4" r="1.3" /></g>
  </svg>

  {#if id === 's0'}
    <!-- Calls & texts: the phone rings, the call pill drops onto the laptop, a tap answers, sound plays on the PC -->
    <svg viewBox="0 0 360 220">
      <g class="ripples">
        <circle class="rip" cx="72" cy="100" r="44" /><circle class="rip r2" cx="72" cy="100" r="44" />
      </g>
      <g class="s0-phone">
        <rect class="dev" x="40" y="40" width="64" height="120" rx="13" />
        <rect class="scr" x="46" y="50" width="52" height="100" rx="8" />
        <circle class="soft" cx="72" cy="82" r="12" />
        <rect class="ln" x="58" y="101" width="28" height="5" rx="2.5" />
        <rect class="ln f" x="62" y="110" width="20" height="4" rx="2" />
        <circle class="ok" cx="61" cy="134" r="7" /><circle class="no" cx="83" cy="134" r="7" />
      </g>

      <rect class="dev" x="160" y="38" width="176" height="112" rx="9" />
      <rect class="scr" x="168" y="46" width="160" height="96" rx="5" />
      <rect class="dev" x="148" y="150" width="200" height="10" rx="5" />

      <g class="s0-pill">
        <rect class="glass" x="196" y="54" width="104" height="28" rx="14" />
        <circle class="soft" cx="211" cy="68" r="8" />
        <rect class="ln" x="223" y="62" width="34" height="4.5" rx="2" />
        <rect class="ln f" x="223" y="70" width="22" height="3.5" rx="1.75" />
        <circle class="ok" cx="270" cy="68" r="7" />
        <circle class="no s0-no" cx="287" cy="68" r="7" />
      </g>
      <circle class="tap s0-tap" cx="270" cy="68" r="7" />
      <path class="cur s0-cur" d="M0 0 L0 15 L4 11 L7 18 L10 17 L7 10 L12 10 Z" />

      <g class="s0-waves">
        {#each [0, 1, 2, 3, 4, 5, 6] as i (i)}<rect class="bar b{i % 4}" x={227 + i * 7} y="94" width="4" height="22" rx="2" />{/each}
      </g>
      <g class="s0-msg">
        <rect class="bubble" x="178" y="118" width="74" height="18" rx="9" />
        <rect class="ln" x="186" y="125" width="44" height="4" rx="2" />
      </g>
    </svg>
  {:else if id === 's1'}
    <!-- Copy here, paste there: a selection is copied on the phone, flies to the laptop, a file drops in -->
    <svg viewBox="0 0 360 220">
      <rect class="dev" x="40" y="40" width="64" height="120" rx="13" />
      <rect class="scr" x="46" y="50" width="52" height="100" rx="8" />
      <rect class="s1-sel" x="52" y="69" width="42" height="11" rx="3" />
      <rect class="ln" x="55" y="62" width="36" height="4" rx="2" />
      <rect class="ln hi" x="55" y="72.5" width="34" height="4" rx="2" />
      <rect class="ln" x="55" y="83" width="38" height="4" rx="2" />
      <rect class="ln" x="55" y="93" width="26" height="4" rx="2" />
      <g class="s1-copied">
        <rect class="chipbg" x="50" y="112" width="44" height="15" rx="7.5" />
        <text class="chiptx" x="72" y="122.5" text-anchor="middle">Copied</text>
      </g>

      <rect class="dev" x="160" y="38" width="176" height="112" rx="9" />
      <rect class="scr" x="168" y="46" width="160" height="96" rx="5" />
      <rect class="dev" x="148" y="150" width="200" height="10" rx="5" />
      <rect class="ln f" x="180" y="58" width="60" height="4" rx="2" />
      <rect class="ln s1-paste" x="180" y="70" width="80" height="5" rx="2.5" />
      <rect class="s1-caret" x="263" y="68" width="1.6" height="9" rx=".8" />

      <g class="s1-clip">
        <rect class="card" x="58" y="64" width="34" height="22" rx="5" />
        <rect class="ln hi" x="63" y="70" width="24" height="3.5" rx="1.75" />
        <rect class="ln" x="63" y="77" width="16" height="3" rx="1.5" />
      </g>

      <g class="s1-file">
        <path class="doc" d="M286 88 h16 l8 8 v24 a3 3 0 0 1 -3 3 h-21 a3 3 0 0 1 -3 -3 v-29 a3 3 0 0 1 3 -3 z" />
        <path class="fold" d="M302 88 v8 h8" />
        <rect class="ln" x="288" y="104" width="16" height="3" rx="1.5" />
        <rect class="ln" x="288" y="110" width="11" height="3" rx="1.5" />
      </g>
      <g class="s1-ok">
        <circle class="okbg" cx="312" cy="122" r="7" />
        <path class="tick" d="M308.8 122.2 l2.2 2.2 l4.2 -4.6" />
      </g>
    </svg>
  {:else if id === 's2'}
    <!-- Never lose your phone: it rings, the batteries fill, and it says where it was last -->
    <svg viewBox="0 0 360 220">
      <g class="ripples">
        <circle class="rip" cx="180" cy="100" r="46" /><circle class="rip r2" cx="180" cy="100" r="46" /><circle class="rip r3" cx="180" cy="100" r="46" />
      </g>
      <g class="s2-phone">
        <rect class="dev" x="148" y="40" width="64" height="120" rx="13" />
        <rect class="scr" x="154" y="50" width="52" height="100" rx="8" />
        <circle class="s2-glow" cx="180" cy="94" r="15" />
        <path class="bell" d="M174 98 v-6 a6 6 0 0 1 12 0 v6 l2 2 h-16 z M178 102.5 a2 2 0 0 0 4 0" />
      </g>

      {#each [[62, 92, 72, 'Laptop'], [298, 92, 88, 'Desk'], [298, 158, 54, 'Buds']] as [cx, cy, lv, nm], k (k)}
        <g class="batt">
          <circle class="trk" cx={cx} cy={cy} r="20" />
          <circle class="lvl l{k}" cx={cx} cy={cy} r="20" pathLength="100" />
          <text class="pct" x={cx} y={Number(cy) + 4} text-anchor="middle">{lv}%</text>
          <text class="nm" x={cx} y={Number(cy) + 34} text-anchor="middle">{nm}</text>
        </g>
      {/each}

      <g class="s2-where">
        <rect class="glass" x="112" y="172" width="136" height="24" rx="12" />
        <circle class="pinbg" cx="126" cy="184" r="6" />
        <text class="where" x="138" y="188">Bedroom · 2 min ago</text>
      </g>
    </svg>
  {:else if id === 's3'}
    <!-- Use one PC from another: an app window lifts off the desktop, lands on the laptop, goes full screen -->
    <svg viewBox="0 0 360 220">
      <rect class="dev" x="16" y="34" width="156" height="102" rx="8" />
      <rect class="scr" x="23" y="41" width="142" height="88" rx="4" />
      <rect class="dev" x="84" y="136" width="20" height="14" />
      <rect class="dev" x="64" y="150" width="60" height="6" rx="3" />
      <rect class="ghost" x="40" y="58" width="84" height="54" rx="4" />

      <path class="link" d="M150 156 C 190 186, 230 186, 270 162" />

      <rect class="dev" x="196" y="48" width="152" height="100" rx="8" />
      <rect class="scr" x="204" y="56" width="136" height="84" rx="4" />
      <rect class="dev" x="186" y="148" width="172" height="9" rx="4.5" />

      <g class="s3-win">
        <rect class="card" x="40" y="58" width="84" height="54" rx="4" />
        <rect class="tbar" x="40" y="58" width="84" height="9" rx="4" />
        <circle class="no" cx="117" cy="62.5" r="2" />
        <rect class="ln hi" x="47" y="74" width="30" height="3.5" rx="1.75" />
        <rect class="ln" x="53" y="81" width="44" height="3.5" rx="1.75" />
        <rect class="ln" x="53" y="88" width="36" height="3.5" rx="1.75" />
        <rect class="ln hi" x="47" y="95" width="22" height="3.5" rx="1.75" />
        <rect class="ln" x="47" y="102" width="40" height="3.5" rx="1.75" />
      </g>
      <path class="cur s3-cur" d="M0 0 L0 15 L4 11 L7 18 L10 17 L7 10 L12 10 Z" />

      <g class="s3-fps">
        <rect class="chipbg" x="294" y="28" width="50" height="16" rx="8" />
        <text class="chiptx" x="319" y="39.5" text-anchor="middle">60 fps</text>
      </g>
    </svg>
  {:else if id === 's4'}
    <!-- Music & calls, quietly: a slim bar at the top of the screen opens into the island -->
    <svg viewBox="0 0 360 220">
      <defs>
        <linearGradient id="tour-art-g" x1="0" y1="0" x2="1" y2="1">
          <stop offset="0" stop-color="#34d399" /><stop offset="1" stop-color="#6366f1" />
        </linearGradient>
      </defs>
      <rect class="dev" x="34" y="20" width="292" height="170" rx="11" />
      <rect class="scr" x="42" y="28" width="276" height="154" rx="6" />
      <rect class="faux" x="60" y="80" width="110" height="76" rx="5" />
      <rect class="faux" x="186" y="96" width="112" height="64" rx="5" />

      <rect class="s4-bar" x="152" y="33" width="56" height="5" rx="2.5" />
      <g class="s4-isl">
        <rect class="island" x="104" y="32" width="152" height="44" rx="22" />
        <g class="s4-music">
          <rect x="112" y="38" width="32" height="32" rx="9" fill="url(#tour-art-g)" />
          <rect class="il" x="151" y="43" width="54" height="5" rx="2.5" />
          <rect class="il f" x="151" y="52" width="36" height="4" rx="2" />
          <rect class="il f" x="151" y="62" width="60" height="2.5" rx="1.25" />
          <rect class="ilive s4-prog" x="151" y="62" width="60" height="2.5" rx="1.25" />
          {#each [0, 1, 2, 3] as i (i)}<rect class="bar b{i}" x={222 + i * 6} y="43" width="3.5" height="20" rx="1.75" />{/each}
        </g>
        <g class="s4-call">
          <circle class="soft" cx="128" cy="54" r="13" />
          <rect class="il" x="151" y="46" width="44" height="5" rx="2.5" />
          <rect class="il f" x="151" y="55" width="28" height="4" rx="2" />
          <circle class="ok" cx="222" cy="54" r="9" /><circle class="no" cx="243" cy="54" r="9" />
        </g>
      </g>
      <path class="cur s4-cur" d="M0 0 L0 15 L4 11 L7 18 L10 17 L7 10 L12 10 Z" />
    </svg>
  {:else if id === 's5'}
    <!-- One tap for everything: type or tap "Goodnight", every device locks, goes quiet, sleeps -->
    <svg viewBox="0 0 360 220">
      <rect class="glass" x="64" y="16" width="232" height="30" rx="15" />
      <circle class="mag" cx="84" cy="31" r="5" /><path class="mag" d="M87.6 34.6 l3.4 3.4" />
      <text class="typed" x="100" y="35.5">goodnight</text>
      <rect class="s5-cover" x="98" y="20" width="72" height="22" />
      <rect class="s5-caret" x="100" y="24" width="1.5" height="14" rx=".75" />
      <rect class="kbdbg" x="244" y="23" width="42" height="16" rx="5" />
      <text class="kbdtx" x="265" y="34.5" text-anchor="middle">{modKey}</text>

      <g class="s5-tile">
        <rect class="tile" x="36" y="70" width="104" height="104" rx="22" />
        <path class="moon" d="M96 104 a16 16 0 1 1 -18 -18 a12.5 12.5 0 0 0 18 18 z" />
        <text class="tilet" x="88" y="152" text-anchor="middle">Goodnight</text>
      </g>
      <rect class="s5-ring" x="32" y="66" width="112" height="112" rx="25" />

      {#each [['Desk', 'Locked'], ['Laptop', 'Asleep'], ['Pixel', 'Silent']] as [nm, st], k (k)}
        <g class="row r{k}">
          <rect class="rowbg" x="162" y={72 + k * 36} width="168" height="28" rx="14" />
          {#if k === 0}<rect class="glyph" x="176" y={80 + k * 36} width="15" height="10" rx="2" />
          {:else if k === 1}<rect class="glyph" x="177" y={80 + k * 36} width="13" height="9" rx="2" /><rect class="glyph" x="174" y={90 + k * 36} width="19" height="2" rx="1" />
          {:else}<rect class="glyph" x="179" y={78 + k * 36} width="9" height="15" rx="2.5" />{/if}
          <text class="rown" x="202" y={90 + k * 36}>{nm}</text>
          <g class="st">
            <circle class="stdot" cx="262" cy={86 + k * 36} r="3" />
            <text class="stx" x="270" y={90 + k * 36}>{st}</text>
          </g>
        </g>
      {/each}
    </svg>
  {:else if id === 's6'}
    <!-- Phone notifications on your PC: cards fly from the phone into a stack on the PC; one is swiped away on the PC
         and leaves the phone too; then Do Not Disturb turns on on both at once -->
    <svg viewBox="0 0 360 220">
      <rect class="dev" x="40" y="40" width="64" height="120" rx="13" />
      <rect class="scr" x="46" y="50" width="52" height="100" rx="8" />
      {#each [0, 1, 2] as k (k)}
        <g class="s6-p p{k}">
          <rect class="ncard" x="50" y={62 + k * 19} width="44" height="15" rx="4" />
          <circle class="adot a{k}" cx="56" cy={69.5 + k * 19} r="3" />
          <rect class="ln" x="62" y={65 + k * 19} width="26" height="3" rx="1.5" />
          <rect class="ln f" x="62" y={71 + k * 19} width="18" height="2.5" rx="1.25" />
        </g>
      {/each}
      <rect class="s6-hush" x="46" y="50" width="52" height="100" rx="8" />
      <g class="s6-dnd">{@render moon(85, 52.5, 8)}</g>

      <rect class="dev" x="160" y="38" width="176" height="112" rx="9" />
      <rect class="scr" x="168" y="46" width="160" height="96" rx="5" />
      <rect class="dev" x="148" y="150" width="200" height="10" rx="5" />
      {#each [[64, 44], [50, 58], [72, 36]] as [w1, w2], k (k)}
        <g class="s6-c c{k}">
          <rect class="ncard" x="186" y={52 + k * 22} width="124" height="18" rx="5" />
          <circle class="adot a{k}" cx="197" cy={61 + k * 22} r="4" />
          <rect class="ln" x="207" y={56 + k * 22} width={w1} height="3.5" rx="1.75" />
          <rect class="ln f" x="207" y={63 + k * 22} width={w2} height="3" rx="1.5" />
        </g>
      {/each}
      <rect class="s6-hush" x="168" y="46" width="160" height="96" rx="5" />
      <g class="s6-dnd">
        <rect class="glass" x="204" y="119" width="88" height="17" rx="8.5" />
        {@render moon(210, 122, 11)}
        <text class="dndtx" x="225" y="130.8">Do Not Disturb</text>
      </g>
      <path class="cur s6-cur" d="M0 0 L0 15 L4 11 L7 18 L10 17 L7 10 L12 10 Z" />
    </svg>
  {:else if id === 's7'}
    <!-- Your phone is a trackpad: a finger glides and the PC pointer follows, a tap clicks a text box, a keyboard pops
         up and the words type onto the PC -->
    <svg viewBox="0 0 360 220">
      <rect class="dev" x="40" y="40" width="64" height="120" rx="13" />
      <rect class="scr" x="46" y="50" width="52" height="100" rx="8" />
      <text class="padtx" x="72" y="62" text-anchor="middle">Trackpad</text>
      <rect class="pad" x="50" y="66" width="44" height="44" rx="6" />
      <g class="s7-kb">
        <rect class="kbp" x="46" y="112" width="52" height="38" rx="6" />
        {#each [0, 1] as r (r)}
          {#each [0, 1, 2, 3, 4, 5] as c (c)}<rect class="key" x={48.2 + c * 8.2} y={115 + r * 10.5} width="6.6" height="8" rx="1.6" />{/each}
        {/each}
        <rect class="key" x="48.2" y="136" width="8" height="8" rx="1.6" />
        <rect class="key" x="58.4" y="136" width="27.2" height="8" rx="1.6" />
        <rect class="key" x="87.6" y="136" width="8" height="8" rx="1.6" />
        {#each [[56.4, 115, 6.6], [72.8, 125.5, 6.6], [81, 115, 6.6], [48.2, 125.5, 6.6], [58.4, 136, 27.2]] as [x, y, w], k (k)}
          <rect class="s7-k k{k}" {x} {y} width={w} height="8" rx="1.6" />
        {/each}
      </g>
      {#each [3, 2, 1] as k (k)}<circle class="s7-trail t{k}" cx="0" cy="0" r={6 - k * 1.2} />{/each}
      <circle class="s7-dot" cx="0" cy="0" r="6" />

      <rect class="dev" x="160" y="38" width="176" height="112" rx="9" />
      <rect class="scr" x="168" y="46" width="160" height="96" rx="5" />
      <rect class="dev" x="148" y="150" width="200" height="10" rx="5" />
      <rect class="faux" x="178" y="54" width="140" height="80" rx="5" />
      <rect class="ln f" x="188" y="60" width="40" height="4" rx="2" />
      <rect class="card" x="186" y="70" width="124" height="20" rx="5" />
      <text class="s7-tx" x="194" y="84">Hi from the sofa</text>
      <rect class="s7-cover" x="191" y="72.5" width="96" height="15" />
      <rect class="ln f" x="188" y="98" width="100" height="3.5" rx="1.75" />
      <rect class="ln f" x="188" y="106" width="76" height="3.5" rx="1.75" />
      <rect class="ln f" x="188" y="114" width="88" height="3.5" rx="1.75" />
      <circle class="tap s7-tap" cx="202" cy="78" r="6" />
      <path class="cur s7-cur" d="M0 0 L0 15 L4 11 L7 18 L10 17 L7 10 L12 10 Z" />
    </svg>
  {:else if id === 's8'}
    <!-- Wake, lock, sleep from anywhere: taps on the phone send pulses; a dark PC wakes up glowing, another one locks,
         the laptop drifts off on a timer -->
    <svg viewBox="0 0 360 220">
      <rect class="dev" x="28" y="50" width="64" height="120" rx="13" />
      <rect class="scr" x="34" y="60" width="52" height="100" rx="8" />
      {#each ['wake', 'lock', 'sleep'] as nm, k (k)}
        <circle class="btnc" cx="60" cy={82 + k * 28} r="11" />
        <g class="gl2">{@render ico(nm, 53, 75 + k * 28, 14)}</g>
        <circle class="tap s8-tap t{k}" cx="60" cy={82 + k * 28} r="11" />
      {/each}

      <rect class="s8-glow" x="140" y="18" width="96" height="60" rx="6" />
      <rect class="dev" x="140" y="18" width="96" height="60" rx="6" />
      <rect class="scr" x="145" y="23" width="86" height="50" rx="3" />
      <rect class="faux" x="152" y="30" width="44" height="30" rx="3" />
      <rect class="ln hi" x="157" y="36" width="24" height="3" rx="1.5" />
      <rect class="ln" x="157" y="43" width="32" height="3" rx="1.5" />
      <rect class="ln" x="203" y="32" width="20" height="3" rx="1.5" />
      <rect class="ln f" x="203" y="39" width="16" height="3" rx="1.5" />
      <rect class="s8-off" x="145" y="23" width="86" height="50" rx="3" />
      <rect class="dev" x="182" y="78" width="12" height="6" />
      <rect class="dev" x="170" y="84" width="36" height="4" rx="2" />

      <rect class="dev" x="254" y="62" width="92" height="60" rx="6" />
      <rect class="scr" x="259" y="67" width="82" height="50" rx="3" />
      <rect class="ln" x="266" y="74" width="40" height="3" rx="1.5" />
      <rect class="ln f" x="266" y="81" width="56" height="3" rx="1.5" />
      <rect class="ln f" x="266" y="88" width="30" height="3" rx="1.5" />
      <rect class="s8-dim d2" x="259" y="67" width="82" height="50" rx="3" />
      <g class="s8-lock">
        <path class="shk s8-shk" d="M295 92 v-4 a5 5 0 0 1 10 0 v4" />
        <rect class="lockb" x="292" y="91" width="16" height="13" rx="3" />
      </g>
      <rect class="dev" x="294" y="122" width="12" height="6" />
      <rect class="dev" x="282" y="128" width="36" height="4" rx="2" />

      <rect class="dev" x="150" y="136" width="92" height="54" rx="6" />
      <rect class="scr" x="156" y="142" width="80" height="42" rx="3" />
      <rect class="ln" x="163" y="149" width="36" height="3" rx="1.5" />
      <rect class="ln f" x="163" y="156" width="52" height="3" rx="1.5" />
      <rect class="s8-dim d3" x="156" y="142" width="80" height="42" rx="3" />
      <g class="s8-zz">
        <text class="zz z0" x="204" y="176">z</text><text class="zz z1" x="212" y="168">z</text><text class="zz z2" x="221" y="159">Z</text>
      </g>
      <rect class="dev" x="140" y="190" width="112" height="7" rx="3.5" />

      <g class="s8-chip">
        <rect class="glass" x="256" y="160" width="88" height="18" rx="9" />
        <g class="gl2">{@render ico('timer', 262, 163, 12)}</g>
        <text class="chip2" x="278" y="172.3">Sleep in 30 min</text>
      </g>
      {#each [0, 1, 2] as k (k)}<circle class="s8-pulse p{k}" cx="0" cy="0" r="3.5" />{/each}
    </svg>
  {:else if id === 's9'}
    <!-- Every battery at a glance: five rings fill one after another; the mouse runs low and turns amber; the earbuds
         ring so you can find them -->
    <svg viewBox="0 0 360 220">
      <g class="s9-rips">
        <circle class="rip" cx="180" cy="84" r="16" /><circle class="rip r2" cx="180" cy="84" r="16" />
      </g>
      {#each [['laptop', 'Laptop', 82], ['phone', 'Phone', 64], ['headphones', 'Buds', 48], ['watch', 'Watch', 71], ['mouse', 'Mouse', 14]] as [ic, nm, lv], k (k)}
        {@const cx = 52 + k * 64}
        <g class="s9-b" style:--k={k}>
          <circle class="trk" {cx} cy="84" r="20" />
          <circle class="lvl s9-lv" {cx} cy="84" r="20" pathLength="100" style:--off={100 - Number(lv)} />
          {#if k === 4}<circle class="lvl s9-lv s9-warn" {cx} cy="84" r="20" pathLength="100" style:--off={100 - Number(lv)} />{/if}
          <g class="gl" class:s9-wig={k === 2}>{@render ico(String(ic), cx - 8, 76, 16)}</g>
          <text class="pct" x={cx} y="122" text-anchor="middle">{lv}%</text>
          <text class="nm" x={cx} y="134" text-anchor="middle">{nm}</text>
        </g>
      {/each}
      <g class="s9-ring">
        <rect class="chipbg" x="150" y="146" width="60" height="16" rx="8" />
        <text class="chiptx" x="180" y="157.5" text-anchor="middle">Ringing</text>
      </g>
      <g class="s9-low">
        <rect class="warnbg" x="274" y="146" width="68" height="16" rx="8" />
        <text class="chiptx" x="308" y="157.5" text-anchor="middle">Charge soon</text>
      </g>
    </svg>
  {:else if id === 's10'}
    <!-- Left something behind: the phone walks away from the earbuds and a tag at home, the distance grows, the phone
         buzzes and says where they were left -->
    <svg viewBox="0 0 360 220">
      <defs><clipPath id="tour-s10-clip"><rect class="s10-clipr" x="104" y="126" width="136" height="20" /></clipPath></defs>
      <ellipse class="s10-home" cx="70" cy="150" rx="46" ry="11" />
      <g class="s10-pin">{@render ico('map_pin', 57, 90, 26)}</g>
      <text class="nm" x="70" y="178" text-anchor="middle">Home</text>
      <circle class="btnc" cx="50" cy="136" r="13" /><g class="gl">{@render ico('headphones', 43, 129, 14)}</g>
      <circle class="btnc" cx="90" cy="136" r="13" /><g class="gl">{@render ico('tag', 83, 129, 14)}</g>
      <g class="s10-dg" clip-path="url(#tour-s10-clip)"><path class="s10-dist" d="M108 136 H236" /></g>
      <text class="s10-m" x="172" y="128" text-anchor="middle">120 m</text>
      <g class="s10-ph">
        <g class="s10-buzz">
          <rect class="dev" x="240" y="104" width="34" height="62" rx="8" />
          <rect class="scr" x="244" y="111" width="26" height="48" rx="5" />
          <circle class="s10-glow" cx="257" cy="133" r="8" />
          <rect class="ln f" x="250" y="148" width="14" height="3" rx="1.5" />
        </g>
      </g>
      <g class="s10-alert">
        <rect class="glass" x="168" y="24" width="168" height="40" rx="13" />
        <circle class="soft" cx="189" cy="44" r="12" />
        <g class="gl2">{@render ico('headphones', 182, 37, 14)}</g>
        <text class="alt" x="208" y="41.5">Buds left at Home</text>
        <text class="alts" x="208" y="54">Find Hub · 120 m away</text>
      </g>
    </svg>
  {:else if id === 's11'}
    <!-- Your music, any device: play on the PC starts the phone's music, the output flips to headphones, the volume
         goes up on both -->
    <svg viewBox="0 0 360 220">
      <defs>
        <linearGradient id="tour-art-g11" x1="0" y1="0" x2="1" y2="1">
          <stop offset="0" stop-color="#f59e0b" /><stop offset="1" stop-color="#ec4899" />
        </linearGradient>
      </defs>
      <rect class="dev" x="24" y="38" width="176" height="112" rx="9" />
      <rect class="scr" x="32" y="46" width="160" height="96" rx="5" />
      <rect class="dev" x="12" y="150" width="200" height="10" rx="5" />
      <rect class="rowbg" x="44" y="56" width="136" height="76" rx="8" />
      <rect x="52" y="64" width="30" height="30" rx="6" fill="url(#tour-art-g11)" />
      <rect class="ln" x="90" y="70" width="56" height="5" rx="2.5" />
      <rect class="ln f" x="90" y="79" width="36" height="4" rx="2" />
      <rect class="ln f" x="52" y="102" width="120" height="3" rx="1.5" />
      <rect class="s11-prog" x="52" y="102" width="120" height="3" rx="1.5" />
      <g class="gl">{@render ico('previous', 57, 113, 10)}{@render ico('next', 93, 113, 10)}</g>
      <circle class="ok" cx="80" cy="118" r="9" />
      <path class="pp s11-play" d="M77 113.5 v9 l7.5 -4.5 z" />
      <g class="s11-pause"><rect class="pp" x="76.3" y="114" width="2.8" height="8" rx="1" /><rect class="pp" x="80.9" y="114" width="2.8" height="8" rx="1" /></g>
      <circle class="tap s11-tap" cx="80" cy="118" r="9" />
      <g class="gl">{@render ico('volume_down', 109, 113, 10)}</g>
      <rect class="ln f" x="124" y="116.5" width="48" height="3" rx="1.5" />
      <rect class="s11-vf" x="124" y="116.5" width="48" height="3" rx="1.5" />
      <circle class="s11-kn" cx="162.4" cy="118" r="4" />

      <rect class="dev" x="260" y="40" width="64" height="120" rx="13" />
      <rect class="scr" x="266" y="50" width="52" height="100" rx="8" />
      <g class="s11-art"><rect x="274" y="58" width="36" height="36" rx="7" fill="url(#tour-art-g11)" /></g>
      <rect class="ln" x="276" y="100" width="32" height="4.5" rx="2.25" />
      <rect class="ln f" x="280" y="108" width="24" height="3.5" rx="1.75" />
      <g class="s11-eq">{#each [0, 1, 2, 3] as i (i)}<rect class="bar b{i}" x={284 + i * 5} y="114" width="3" height="12" rx="1.5" />{/each}</g>
      <rect class="ln f" x="274" y="133" width="36" height="2.5" rx="1.25" />
      <rect class="s11-prog" x="274" y="133" width="36" height="2.5" rx="1.25" />
      <g class="s11-vp">
        <rect class="vpbg" x="310" y="62" width="7" height="44" rx="3.5" />
        <rect class="s11-vpf" x="310" y="62" width="7" height="44" rx="3.5" />
      </g>

      <g class="s11-out">
        <rect class="glass" x="236" y="172" width="112" height="24" rx="12" />
        <g class="s11-oa"><g class="gl2">{@render ico('speaker', 248, 178, 12)}</g><text class="chip2" x="266" y="187.5">Speakers</text></g>
        <g class="s11-ob"><g class="gl2">{@render ico('headphones', 248, 178, 12)}</g><text class="chip2" x="266" y="187.5">Headphones</text></g>
      </g>
      <path class="cur s11-cur" d="M0 0 L0 15 L4 11 L7 18 L10 17 L7 10 L12 10 Z" />
    </svg>
  {:else if id === 's12'}
    <!-- Phones talk to each other: a toggle flipped on one phone flips on the other — quiet, torch, silent -->
    <svg viewBox="0 0 360 220">
      <path class="link" d="M150 108 H210" />
      {#each [64, 212] as px, side (px)}
        <rect class="dev" x={px} y="30" width="84" height="156" rx="15" />
        <rect class="scr" x={px + 6} y="40" width="72" height="136" rx="10" />
        <rect class="ln f" x={px + 14} y="47" width="16" height="3" rx="1.5" />
        <rect class="ln f" x={px + 56} y="47" width="14" height="3" rx="1.5" />
        {#each ['Quiet', 'Torch', 'Silent'] as lb, k (k)}
          {@const y = 62 + k * 30}
          <rect class="qoff" x={px + 12} {y} width="60" height="22" rx="11" />
          <g class="gl">{@render qs(k, px + 19, y + 5)}</g>
          <text class="qtx" x={px + 36} y={y + 14.5}>{lb}</text>
          <g class="s12-on {side ? 'b' : 'a'}{k}">
            <rect class="qon" x={px + 12} {y} width="60" height="22" rx="11" />
            <g class="gon">{@render qs(k, px + 19, y + 5)}</g>
            <text class="qtx on" x={px + 36} y={y + 14.5}>{lb}</text>
          </g>
          {#if !side}<circle class="tap s12-tap t{k}" cx={px + 25} cy={y + 11} r="8" />{/if}
        {/each}
        <rect class="ln f" x={px + 30} y="164" width="24" height="3" rx="1.5" />
      {/each}
      {#each [0, 1, 2] as k (k)}<circle class="s12-pulse p{k}" cx="0" cy="0" r="3" />{/each}
      <circle class="badge" cx="180" cy="108" r="10" />
      <g class="gl2">{@render ico('link', 174, 102, 12)}</g>
    </svg>
  {:else if id === 's13'}
    <!-- Your PC in your pocket: the phone shows the PC's screen; switch to Control, tap a button, drag a window — the
         PC follows -->
    <svg viewBox="0 0 360 220">
      <path class="link" d="M158 96 C 142 96, 136 84, 120 84" />
      <rect class="dev" x="40" y="24" width="76" height="164" rx="15" />
      <rect class="scr" x="46" y="34" width="64" height="144" rx="10" />
      <text class="ptitle" x="53" y="50">Desk</text>
      <circle class="ok" cx="102" cy="46.5" r="2.5" />
      <rect class="mini" x="48" y="62" width="60" height="36" rx="3" />
      <rect class="ln" x="48" y="95" width="60" height="3" rx="1" />
      <g class="s13-mwin">
        <rect class="card thin" x="56.3" y="67.5" width="39.8" height="24.2" rx="2" />
        <rect class="tbar" x="56.3" y="67.5" width="39.8" height="3.4" rx="1.5" />
        <rect class="ln hi" x="59" y="74" width="18" height="1.6" rx=".8" />
        <rect class="ln" x="59" y="77.5" width="27" height="1.4" rx=".7" />
        <rect class="btnoff" x="82.3" y="85.1" width="10.8" height="3.7" rx="1.85" />
        <rect class="okbg s13-on" x="82.3" y="85.1" width="10.8" height="3.7" rx="1.85" />
      </g>
      <rect class="ln f" x="52" y="108" width="40" height="3" rx="1.5" />
      <rect class="ln f" x="52" y="115" width="28" height="3" rx="1.5" />
      <rect class="qoff" x="52" y="150" width="52" height="18" rx="9" />
      <rect class="soft s13-knob" x="53.5" y="151.5" width="24.5" height="15" rx="7.5" />
      <g class="gl">{@render ico('show', 60, 153.5, 11)}{@render ico('pointer', 85, 153.5, 11)}</g>
      <circle class="tap s13-tap" cx="87.7" cy="87" r="5" />
      <circle class="s13-fin" cx="0" cy="0" r="5.5" />

      <rect class="dev" x="160" y="30" width="180" height="112" rx="9" />
      <rect class="scr" x="167" y="37" width="166" height="98" rx="5" />
      <rect class="dev" x="240" y="142" width="20" height="12" />
      <rect class="dev" x="222" y="154" width="56" height="6" rx="3" />
      <g class="s13-win">
        <rect class="card" x="190" y="52" width="110" height="66" rx="4" />
        <rect class="tbar" x="190" y="52" width="110" height="9" rx="4" />
        <circle class="no" cx="293" cy="56.5" r="2" />
        <rect class="ln hi" x="198" y="68" width="50" height="4" rx="2" />
        <rect class="ln" x="198" y="77" width="76" height="3.5" rx="1.75" />
        <rect class="ln" x="198" y="85" width="60" height="3.5" rx="1.75" />
        <rect class="btnoff" x="262" y="100" width="30" height="10" rx="5" />
        <g class="s13-on"><rect class="okbg" x="262" y="100" width="30" height="10" rx="5" /><path class="tick" d={tick(277, 105, 5)} /></g>
      </g>
      <circle class="tap s13-tap" cx="277" cy="105" r="6" />
      <path class="cur s13-cur" d="M0 0 L0 15 L4 11 L7 18 L10 17 L7 10 L12 10 Z" />
    </svg>
  {:else if id === 's14'}
    <!-- Connects any way it can: anywhere (Tailscale), home Wi-Fi, Bluetooth with no internet — each lights up and
         checks in turn; always encrypted -->
    <svg viewBox="0 0 360 220">
      {#each ['M126 92 C 156 22, 236 22, 264 92', 'M126 104 H264', 'M126 116 C 156 186, 236 186, 264 116'] as d, k (k)}
        <path class="p14" {d} />
        <path class="p14on o{k}" {d} />
      {/each}
      <rect class="dev" x="22" y="70" width="100" height="64" rx="7" />
      <rect class="scr" x="28" y="76" width="88" height="52" rx="4" />
      <rect class="ln hi" x="36" y="86" width="34" height="3.5" rx="1.75" />
      <rect class="ln" x="36" y="94" width="56" height="3.5" rx="1.75" />
      <rect class="ln f" x="36" y="102" width="44" height="3.5" rx="1.75" />
      <rect class="dev" x="12" y="134" width="120" height="7" rx="3.5" />
      <rect class="dev" x="266" y="58" width="50" height="92" rx="10" />
      <rect class="scr" x="271" y="66" width="40" height="76" rx="6" />
      <rect class="ln hi" x="277" y="78" width="22" height="3" rx="1.5" />
      <rect class="ln" x="277" y="85" width="28" height="3" rx="1.5" />
      <rect class="ln f" x="277" y="92" width="18" height="3" rx="1.5" />
      {#each [['globe', 'Anywhere', 39.5], ['wifi', 'Wi‑Fi', 104], ['bluetooth', 'Bluetooth', 168.5]] as [ic, lb, cy], k (k)}
        {@const y = Number(cy)}
        <g class="s14-pill k{k}">
          <rect class="rowbg" x="157" y={y - 11} width="76" height="22" rx="11" />
          <g class="gl2">{@render ico(String(ic), 165, y - 6, 12)}</g>
          <text class="chip2" x="182" y={y + 3.2}>{lb}</text>
        </g>
        <g class="s14-ck c{k}">{@render check(233, y - 9, 6)}</g>
      {/each}
      <g class="s14-lock">
        <rect class="glass" x="118" y="190" width="124" height="20" rx="10" />
        <g class="gl2">{@render ico('lock', 127, 194, 12)}</g>
        <text class="chip2" x="144" y="203.5">End-to-end encrypted</text>
      </g>
    </svg>
  {:else if id === 'phone_mirror'}
    <!-- Your phone on your PC: the phone's screen opens in a window on the laptop; a click there taps the phone, the
         chat app opens on both, words typed on the PC land in it and send -->
    <svg viewBox="0 0 360 220">
      <rect class="dev" x="16" y="26" width="214" height="136" rx="9" />
      <rect class="scr" x="24" y="34" width="198" height="120" rx="5" />
      <rect class="dev" x="4" y="162" width="238" height="10" rx="5" />
      <rect class="faux" x="34" y="46" width="44" height="30" rx="4" />
      <rect class="faux" x="158" y="98" width="54" height="44" rx="4" />
      <path class="link" d="M234 104 H266" />

      <g class="phone_mirror-win">
        <rect class="card" x="88" y="36" width="58" height="114" rx="6" />
        <rect class="tbar" x="88" y="36" width="58" height="9" rx="4" />
        <circle class="no" cx="140" cy="40.5" r="2" />
        <g transform="translate(92.5 49) scale(.94)">{@render pmscreen('pc')}</g>
      </g>

      <rect class="dev" x="270" y="44" width="64" height="120" rx="13" />
      <g transform="translate(276 54)">{@render pmscreen('ph')}</g>
      <path class="cur phone_mirror-cur" d="M0 0 L0 15 L4 11 L7 18 L10 17 L7 10 L12 10 Z" />
    </svg>
  {:else if id === 'focus'}
    <!-- Focus, everywhere at once: one switch flips, the phone, laptop and desk go quiet one after another; a call from
         someone you allow still gets through -->
    <svg viewBox="0 0 360 220">
      <rect class="glass" x="112" y="18" width="136" height="34" rx="17" />
      {@render moon(124, 26, 18)}
      <text class="focus-t" x="150" y="40">Focus</text>
      <rect class="qoff" x="206" y="26" width="32" height="18" rx="9" />
      <rect class="qon focus-on" x="206" y="26" width="32" height="18" rx="9" />
      <circle class="focus-knob" cx="229" cy="35" r="6.5" />
      <circle class="tap focus-tap" cx="222" cy="35" r="9" />

      {#each [['phone', 'Pixel'], ['laptop', 'Laptop'], ['pc', 'Desk']] as [ic, nm], k (k)}
        {@const x = 40 + k * 100}
        <rect class="rowbg" {x} y="72" width="80" height="94" rx="16" />
        <g class="gl">{@render ico(ic, x + 26, 90, 28)}</g>
        <text class="rown" x={x + 40} y="146" text-anchor="middle">{nm}</text>
        <rect class="focus-hush d{k}" {x} y="72" width="80" height="94" rx="16" />
        <circle class="no focus-badge b{k}" cx={x + 66} cy="86" r="5.5" />
        <g class="focus-mn m{k}">{@render moon(x + 58, 79, 14)}</g>
      {/each}
      <g class="focus-rips"><circle class="rip" cx="80" cy="104" r="18" /><circle class="rip r2" cx="80" cy="104" r="18" /></g>
      <g class="focus-allow">
        <rect class="glass" x="102" y="180" width="156" height="24" rx="12" />
        <circle class="okbg" cx="116" cy="192" r="7" />
        <g class="gon">{@render ico('call', 111, 187, 10)}</g>
        <text class="chip2" x="129" y="195">Mom can still call you</text>
      </g>
      <path class="cur focus-cur" d="M0 0 L0 15 L4 11 L7 18 L10 17 L7 10 L12 10 Z" />
    </svg>
  {:else if id === 'timers'}
    <!-- Timers that follow you: a Pomodoro starts on the PC, the same ring counts down on the phone; when it ends both
         check off at once and the phone buzzes -->
    <svg viewBox="0 0 360 220">
      <rect class="dev" x="24" y="38" width="176" height="112" rx="9" />
      <rect class="scr" x="32" y="46" width="160" height="96" rx="5" />
      <rect class="dev" x="12" y="150" width="200" height="10" rx="5" />
      <circle class="trk" cx="78" cy="92" r="28" />
      <circle class="lvl tm-ring" cx="78" cy="92" r="28" pathLength="100" />
      {#each ['25:00', '18:45', '12:30', '6:15'] as t, k (k)}<text class="tm-n n{k}" x="78" y="96" text-anchor="middle">{t}</text>{/each}
      <g class="timers-done">{@render check(78, 92, 14)}</g>
      <text class="rown" x="122" y="80">Pomodoro</text>
      <text class="nm" x="122" y="94">Focus · 25 min</text>
      <rect class="okbg" x="122" y="104" width="48" height="16" rx="8" />
      <text class="chiptx timers-st" x="146" y="115" text-anchor="middle">Start</text>
      <text class="chiptx timers-pa" x="146" y="115" text-anchor="middle">Pause</text>
      <text class="chiptx timers-dn" x="146" y="115" text-anchor="middle">Done</text>
      <circle class="tap timers-tap" cx="146" cy="112" r="8" />

      <path class="link" d="M204 92 H254" />
      <g class="timers-ph">
        <rect class="dev" x="260" y="40" width="64" height="120" rx="13" />
        <rect class="scr" x="266" y="50" width="52" height="100" rx="8" />
        <text class="nm" x="292" y="66" text-anchor="middle">Pomodoro</text>
        <circle class="trk sm" cx="292" cy="92" r="17" />
        <circle class="lvl sm tm-ring" cx="292" cy="92" r="17" pathLength="100" />
        {#each ['25:00', '18:45', '12:30', '6:15'] as t, k (k)}<text class="tm-n sm n{k}" x="292" y="95" text-anchor="middle">{t}</text>{/each}
        <g class="timers-done">{@render check(292, 92, 9)}</g>
        <text class="nm" x="292" y="128" text-anchor="middle">On Desk</text>
      </g>
      <g class="timers-rips"><circle class="rip" cx="292" cy="100" r="40" /><circle class="rip r2" cx="292" cy="100" r="40" /></g>
      <circle class="timers-pulse" cx="0" cy="0" r="3.5" />
      <path class="cur timers-cur" d="M0 0 L0 15 L4 11 L7 18 L10 17 L7 10 L12 10 Z" />
    </svg>
  {:else if id === 'meetings'}
    <!-- Never late for a meeting: the phone's calendar event flies onto the island five minutes early; Join opens the
         call -->
    <svg viewBox="0 0 360 220">
      <defs>
        <linearGradient id="tour-art-gm" x1="0" y1="0" x2="1" y2="1">
          <stop offset="0" stop-color="#60a5fa" /><stop offset="1" stop-color="#6366f1" />
        </linearGradient>
      </defs>
      <rect class="dev" x="16" y="24" width="236" height="150" rx="10" />
      <rect class="scr" x="24" y="32" width="220" height="134" rx="6" />
      <rect class="dev" x="4" y="174" width="260" height="9" rx="4.5" />
      <rect class="faux" x="40" y="96" width="86" height="58" rx="5" />
      <rect class="faux" x="140" y="106" width="88" height="48" rx="5" />

      <g class="meetings-isl">
        <rect class="island" x="40" y="38" width="188" height="44" rx="22" />
        <rect x="48" y="45" width="30" height="30" rx="9" fill="url(#tour-art-gm)" />
        <g class="isl-ic">{@render ico('bell', 55, 52, 16)}</g>
        <text class="isl-t" x="86" y="57">Standup in 5 min</text>
        <text class="isl-s" x="86" y="70">Meet · 10:00</text>
        <g class="meetings-join">
          <rect class="isl-btn" x="184" y="49" width="36" height="22" rx="11" />
          <text class="isl-btx" x="202" y="63.2" text-anchor="middle">Join</text>
        </g>
      </g>
      <circle class="tap meetings-tap" cx="202" cy="60" r="11" />

      <g class="meetings-call">
        <rect class="card" x="70" y="90" width="128" height="66" rx="6" />
        <rect class="tbar" x="70" y="90" width="128" height="9" rx="4" />
        <circle class="no" cx="191" cy="94.5" r="2" />
        {#each [[76, 103], [136, 103], [76, 129], [136, 129]] as [x, y], k (k)}
          <rect class="mini" {x} {y} width="56" height="23" rx="3" />
          <circle class="soft" cx={x + 28} cy={y + 11.5} r="6.5" />
        {/each}
      </g>

      <rect class="dev" x="276" y="48" width="64" height="120" rx="13" />
      <rect class="scr" x="282" y="58" width="52" height="100" rx="8" />
      <rect class="ln" x="288" y="66" width="22" height="3.5" rx="1.75" />
      {#each [78, 98, 118, 138] as y (y)}<rect class="ln f" x="288" {y} width="40" height="1.2" rx=".6" />{/each}
      <rect class="meetings-ev" x="292" y="82" width="36" height="22" rx="4" />
      <text class="meetings-evt" x="296" y="92">Standup</text>
      <text class="meetings-evs" x="296" y="100">10:00</text>
      <rect class="ncard" x="292" y="122" width="36" height="14" rx="4" />
      <g class="meetings-fly">
        <rect class="meetings-ev" x="292" y="82" width="36" height="22" rx="4" />
        <text class="meetings-evt" x="296" y="92">Standup</text>
      </g>
      <path class="cur meetings-cur" d="M0 0 L0 15 L4 11 L7 18 L10 17 L7 10 L12 10 Z" />
    </svg>
  {:else if id === 'triggers'}
    <!-- It knows the moment: the phone walks out of the home zone, "Leave home" fires and the desk PC locks; then the
         other triggers light up in turn -->
    <svg viewBox="0 0 360 220">
      <circle class="triggers-fence" cx="78" cy="104" r="50" />
      <circle class="triggers-flash" cx="78" cy="104" r="50" />
      <g class="gl2">{@render ico('home', 65, 91, 26)}</g>
      <text class="nm" x="78" y="142" text-anchor="middle">Home</text>
      <g class="triggers-ph">
        <rect class="dev" x="100" y="90" width="16" height="28" rx="4" />
        <rect class="scr" x="102.5" y="93" width="11" height="22" rx="2" />
      </g>

      <g class="triggers-chip">
        <rect class="qoff" x="26" y="20" width="104" height="24" rx="12" />
        <g class="gl">{@render ico('map_pin', 36, 26, 12)}</g>
        <text class="qtx" x="54" y="35.5">Leave home</text>
        <g class="triggers-lit">
          <rect class="qon" x="26" y="20" width="104" height="24" rx="12" />
          <g class="gon">{@render ico('map_pin', 36, 26, 12)}</g>
          <text class="qtx on" x="54" y="35.5">Leave home</text>
        </g>
      </g>

      <path class="link" d="M188 104 H222" />
      <circle class="triggers-pulse" cx="0" cy="0" r="3.5" />

      <rect class="dev" x="226" y="58" width="118" height="84" rx="7" />
      <rect class="scr" x="232" y="64" width="106" height="72" rx="4" />
      <rect class="faux" x="240" y="72" width="54" height="40" rx="3" />
      <rect class="ln hi" x="246" y="80" width="26" height="3" rx="1.5" />
      <rect class="ln" x="246" y="87" width="36" height="3" rx="1.5" />
      <rect class="ln f" x="302" y="74" width="26" height="3" rx="1.5" />
      <rect class="ln f" x="302" y="81" width="20" height="3" rx="1.5" />
      <rect class="triggers-dim" x="232" y="64" width="106" height="72" rx="4" />
      <g class="triggers-lock">
        <path class="shk triggers-shk" d="M280 101 v-4 a5 5 0 0 1 10 0 v4" />
        <rect class="lockb" x="277" y="100" width="16" height="13" rx="3" />
      </g>
      <rect class="dev" x="277" y="142" width="16" height="9" />
      <rect class="dev" x="263" y="151" width="44" height="5" rx="2.5" />

      {#each [['pc', 'Sit down'], ['battery_low', 'Battery low'], ['headphones', 'Earbuds in']] as [ic, lb], k (k)}
        {@const x = 30 + k * 104}
        <rect class="qoff" {x} y="176" width="92" height="24" rx="12" />
        <g class="gl">{@render ico(ic, x + 10, 182, 12)}</g>
        <text class="qtx" x={x + 28} y="191.5">{lb}</text>
        <g class="triggers-on k{k}">
          <rect class="qon" {x} y="176" width="92" height="24" rx="12" />
          <g class="gon">{@render ico(ic, x + 10, 182, 12)}</g>
          <text class="qtx on" x={x + 28} y="191.5">{lb}</text>
        </g>
      {/each}
    </svg>
  {:else if id === 'clips'}
    <!-- Every clip, every code: clips from every device stack up in the palette; a one-time code lands on the island,
         Copy, and it joins the top of the list -->
    <svg viewBox="0 0 360 220">
      <defs><clipPath id="tour-clips-clip"><rect x="26" y="56" width="184" height="140" /></clipPath></defs>
      <rect class="glass" x="20" y="18" width="196" height="184" rx="14" />
      <circle class="mag" cx="38" cy="35" r="5" /><path class="mag" d="M41.6 38.6 l3.4 3.4" />
      <text class="nm" x="52" y="39">Clipboard history</text>
      <rect class="kbdbg" x="164" y="27" width="42" height="16" rx="5" />
      <text class="kbdtx" x="185" y="38.5" text-anchor="middle">{modKey}</text>
      <rect class="ln f" x="30" y="51" width="176" height="1" />
      <g clip-path="url(#tour-clips-clip)">
        <g class="clips-list">
          {#each [['phone', 64, 40, 'now'], ['laptop', 90, 56, '2m'], ['pc', 52, 70, '9m'], ['phone', 76, 44, '1h']] as [ic, w1, w2, t], k (k)}
            {@const y = 60 + k * 34}
            <g class="clips-r r{k}">
              <rect class="rowbg" x="30" {y} width="176" height="28" rx="9" />
              <circle class="btnc" cx="45" cy={y + 14} r="9" />
              <g class="gl">{@render ico(String(ic), 40, y + 9, 10)}</g>
              <rect class="ln" x="60" y={y + 8} width={w1} height="4" rx="2" />
              <rect class="ln f" x="60" y={y + 17} width={w2} height="3" rx="1.5" />
              <text class="nm" x="198" y={y + 17.5} text-anchor="end">{t}</text>
            </g>
          {/each}
        </g>
        <g class="clips-new">
          <rect class="card" x="30" y="60" width="176" height="28" rx="9" />
          <circle class="btnc" cx="45" cy="74" r="9" />
          <g class="gl2">{@render ico('key', 40, 69, 10)}</g>
          <text class="rown mono" x="60" y="78">482 913</text>
          <rect class="chipbg" x="164" y="67" width="34" height="14" rx="7" />
          <text class="chiptx" x="181" y="77" text-anchor="middle">Code</text>
        </g>
      </g>

      <g class="clips-isl">
        <rect class="island" x="226" y="46" width="126" height="46" rx="23" />
        <g class="isl-key">{@render ico('key', 236, 61, 16)}</g>
        <text class="isl-s" x="258" y="63">Bank code</text>
        <text class="isl-code mono" x="258" y="79">482 913</text>
        <g class="clips-btn">
          <rect class="isl-btn" x="308" y="59" width="36" height="18" rx="9" />
          <text class="isl-btx s clips-cp" x="326" y="71" text-anchor="middle">Copy</text>
          <text class="isl-btx s clips-cd" x="326" y="71" text-anchor="middle">Copied</text>
        </g>
      </g>
      <circle class="tap clips-tap" cx="326" cy="68" r="9" />
      <g class="clips-fly">
        <rect class="chipbg" x="258" y="68" width="48" height="14" rx="7" />
        <text class="chiptx mono" x="282" y="78" text-anchor="middle">482 913</text>
      </g>
      <path class="cur clips-cur" d="M0 0 L0 15 L4 11 L7 18 L10 17 L7 10 L12 10 Z" />
    </svg>
  {:else if id === 'dev'}
    <!-- Built for developers: a build runs on the other PC and its output streams in here; when it finishes the phone
         pings, and its localhost app is one click away -->
    <svg viewBox="0 0 360 220">
      <rect class="term" x="16" y="24" width="214" height="156" rx="9" />
      <rect class="term-bar" x="16" y="24" width="214" height="18" rx="9" /><rect class="term-bar" x="16" y="33" width="214" height="9" />
      <circle cx="28" cy="33" r="2.6" fill="#f87171" /><circle cx="37" cy="33" r="2.6" fill="#fbbf24" /><circle cx="46" cy="33" r="2.6" fill="#34d399" />
      <text class="term-ti" x="123" y="36" text-anchor="middle">Laptop · ~/app</text>
      <text class="term-tx mono" x="26" y="58"><tspan class="term-pr">$</tspan> npm run build</text>
      <rect class="dev-type" x="35" y="49" width="84" height="12" />
      <g class="dev-lines">
        {#each [['g', 90], ['w', 120], ['w', 70], ['w', 140], ['g', 60], ['w', 110], ['w', 84]] as [c, w], k (k)}
          <rect class="term-l {c}" x="26" y={67 + k * 12} width="5" height="4" rx="1" />
          <rect class="term-l" x="35" y={67 + k * 12} width={w} height="4" rx="2" />
        {/each}
      </g>
      <rect class="dev-cover" x="22" y="63" width="204" height="86" />
      <text class="term-ok mono dev-ok" x="26" y="166">✓ Built in 41 s</text>

      <path class="link" d="M234 110 H268" />
      <circle class="dev-pulse" cx="0" cy="0" r="3.5" />
      <g class="dev-rips"><circle class="rip" cx="304" cy="106" r="30" /><circle class="rip r2" cx="304" cy="106" r="30" /></g>
      <g class="dev-ph">
        <rect class="dev" x="272" y="46" width="64" height="120" rx="13" />
        <rect class="scr" x="278" y="56" width="52" height="100" rx="8" />
        <text class="dev-clock" x="304" y="82" text-anchor="middle">9:41</text>
        <g class="dev-note">
          <rect class="ncard" x="280" y="94" width="48" height="30" rx="6" />
          {@render check(288, 103, 4.5)}
          <text class="alts" x="295" y="106">Laptop</text>
          <text class="dev-nt" x="284" y="118">Build done</text>
        </g>
      </g>
      <g class="dev-chip">
        <rect class="glass" x="38" y="190" width="146" height="22" rx="11" />
        <g class="gl2">{@render ico('globe', 47, 195, 12)}</g>
        <text class="chip2" x="64" y="204.3">localhost:5173 · Open</text>
      </g>
    </svg>
  {:else if id === 'audio'}
    <!-- Your phone, the PC's mic: you talk into the phone and the PC hears it; then the PC's sound flows on to your
         earbuds -->
    <svg viewBox="0 0 360 220">
      <rect class="dev" x="16" y="46" width="64" height="120" rx="13" />
      <rect class="scr" x="22" y="56" width="52" height="100" rx="8" />
      <circle class="soft" cx="48" cy="88" r="17" />
      <g class="gl2">{@render ico('mic', 39, 79, 18)}</g>
      <text class="nm" x="48" y="146" text-anchor="middle">Pixel mic</text>

      <rect class="dev" x="128" y="40" width="136" height="96" rx="8" />
      <rect class="scr" x="134" y="46" width="124" height="84" rx="4" />
      <rect class="dev" x="188" y="136" width="16" height="9" />
      <rect class="dev" x="172" y="145" width="48" height="5" rx="2.5" />
      {#each [['mic', 'Pixel mic'], ['headphones', 'Buds']] as [ic, lb], k (k)}
        {@const y = 56 + k * 38}
        <rect class="rowbg" x="142" {y} width="108" height="26" rx="13" />
        <g class="gl2">{@render ico(ic, 150, y + 7, 12)}</g>
        <text class="chip2" x="167" y={y + 16}>{lb}</text>
      {/each}

      <circle class="btnc" cx="318" cy="96" r="22" />
      <g class="gl">{@render ico('headphones', 307, 85, 22)}</g>
      <text class="nm" x="318" y="134" text-anchor="middle">Buds</text>
      <path class="link" d="M84 96 H124" />
      <path class="link" d="M268 96 H294" />

      <g class="audio-a">
        <g class="audio-rips"><circle class="rip" cx="48" cy="88" r="17" /><circle class="rip r2" cx="48" cy="88" r="17" /></g>
        {#each [0, 1, 2, 3, 4] as i (i)}<rect class="bar b{i % 4}" x={34 + i * 6} y="112" width="4" height="16" rx="2" />{/each}
        {#each [0, 1, 2] as i (i)}<circle class="audio-pk a k{i}" cx="0" cy="0" r="2.4" />{/each}
        <rect class="audio-hl" x="142" y="56" width="108" height="26" rx="13" />
        {#each [0, 1, 2] as i (i)}<rect class="bar b{i}" x={226 + i * 5} y="62" width="3" height="14" rx="1.5" />{/each}
      </g>
      <g class="audio-b">
        {#each [0, 1, 2] as i (i)}<circle class="audio-pk b k{i}" cx="0" cy="0" r="2.4" />{/each}
        <rect class="audio-hl" x="142" y="94" width="108" height="26" rx="13" />
        {#each [0, 1, 2] as i (i)}<rect class="bar b{i + 1}" x={226 + i * 5} y="100" width="3" height="14" rx="1.5" />{/each}
        <circle class="rip" cx="318" cy="96" r="22" /><circle class="rip r2" cx="318" cy="96" r="22" />
      </g>
    </svg>
  {:else if id === 'camera'}
    <!-- Phone camera & screenshots: the phone's live camera opens in a window on the laptop; a screenshot on the phone
         flies over and lands on the PC -->
    <svg viewBox="0 0 360 220">
      <rect class="dev" x="24" y="40" width="64" height="120" rx="13" />
      <rect class="scr" x="30" y="50" width="52" height="100" rx="8" />
      {@render feed(30, 56, 52, 72, true)}
      <circle class="cam-sh" cx="56" cy="139" r="6" /><circle class="cam-shi" cx="56" cy="139" r="4" />
      <circle class="tap camera-tap" cx="56" cy="139" r="6" />
      <rect class="camera-flash" x="30" y="50" width="52" height="100" rx="8" />

      <rect class="dev" x="152" y="34" width="192" height="120" rx="9" />
      <rect class="scr" x="160" y="42" width="176" height="104" rx="5" />
      <rect class="dev" x="140" y="154" width="216" height="10" rx="5" />
      <rect class="faux" x="256" y="52" width="70" height="40" rx="4" />
      <g class="camera-win">
        <rect class="card" x="186" y="48" width="60" height="88" rx="5" />
        <rect class="tbar" x="186" y="48" width="60" height="9" rx="4" />
        <circle class="no" cx="240" cy="52.5" r="2" />
        {@render feed(190, 60, 52, 72, true)}
        <rect class="cam-live" x="194" y="64" width="22" height="9" rx="4.5" />
        <circle class="camera-dot" cx="198.5" cy="68.5" r="1.6" />
        <text class="cam-lt" x="201.5" y="70.6">LIVE</text>
      </g>
      <g class="camera-toast">
        <rect class="glass" x="258" y="104" width="74" height="34" rx="8" />
        {@render feed(263, 110, 16, 22, false)}
        <text class="cam-tt" x="284" y="119">Screenshot</text>
        <text class="cam-ts" x="284" y="129">Saved to PC</text>
      </g>
      <g class="camera-thumb">
        <rect class="card" x="40" y="64" width="32" height="46" rx="3" />
        {@render feed(42, 66, 28, 42, false)}
      </g>
    </svg>
  {:else if id === 'home'}
    <!-- Works with Home Assistant: your Orbit devices flow into Home Assistant as entities; an automation flips
         lock.desk and the desk PC locks -->
    <svg viewBox="0 0 360 220">
      {#each ['M126 62 C 150 62, 150 102, 168 104', 'M126 112 C 146 112, 150 108, 168 108', 'M126 162 C 150 162, 150 114, 168 112'] as d, k (k)}
        <path class="link" {d} />
      {/each}
      {#each [['pc', 'Desk', ''], ['phone', 'Pixel', '82%'], ['headphones', 'Buds', 'In ear']] as [ic, nm, st], k (k)}
        {@const y = 42 + k * 50}
        <g class="home-t t{k}">
          <rect class="rowbg" x="20" {y} width="104" height="40" rx="12" />
          <circle class="btnc" cx="40" cy={y + 20} r="12" />
          <g class="gl2">{@render ico(ic, 33, y + 13, 14)}</g>
          <text class="rown" x="58" y={y + 18}>{nm}</text>
          {#if st}<text class="nm" x="58" y={y + 31}>{st}</text>
          {:else}<text class="nm home-s0" x="58" y={y + 31}>Online</text><text class="stx home-s1" x="58" y={y + 31}>Locked</text>{/if}
        </g>
      {/each}
      {#each [0, 1, 2] as k (k)}<circle class="home-pk p{k}" cx="0" cy="0" r="3" />{/each}
      <circle class="home-back" cx="0" cy="0" r="3" />

      <circle class="home-glow" cx="198" cy="108" r="28" />
      <g class="home-hub">
        <circle class="glass" cx="198" cy="108" r="28" />
        <g class="gl2">{@render ico('home', 184, 94, 28)}</g>
      </g>
      <text class="nm" x="198" y="152" text-anchor="middle">Home Assistant</text>
      <path class="link" d="M228 108 H246" />

      <rect class="glass" x="248" y="34" width="104" height="148" rx="12" />
      <text class="chip2" x="258" y="51">Entities</text>
      {#each ['lock.desk', 'sensor.pixel_battery', 'media_player.desk', 'button.ring_buds'] as e, k (k)}
        {@const y = 60 + k * 28}
        <g class="home-e e{k}">
          <rect class="rowbg" x="254" {y} width="92" height="22" rx="7" />
          <text class="home-et mono" x="259" y={y + 14}>{e}</text>
          {#if k === 0}
            <rect class="qoff" x="324" y={y + 6} width="17" height="10" rx="5" />
            <rect class="qon home-on" x="324" y={y + 6} width="17" height="10" rx="5" />
            <circle class="home-kn" cx="336" cy={y + 11} r="3.5" />
          {/if}
        </g>
      {/each}
    </svg>
  {:else if wall}
    <!-- And everything else: a wall of feature chips pops in, then gently breathes (HTML, for crisp text) -->
    <ul class="wall" aria-label="Also in Orbit">
      {#each TOUR_FEATURES as f, k (f.label)}
        <li class="feat" style:--k={k}>
          <span class="fi"><Icon name={f.icon} size={12} /></span>
          <span class="fl">{f.label}</span>
          {#if f.kbd}<kbd class="fk">{modKey}</kbd>{/if}
        </li>
      {/each}
    </ul>
  {/if}
</div>

<style>
  .art {
    --T: 4.5s; --pop: cubic-bezier(.34, 1.56, .64, 1); --io: cubic-bezier(.65, 0, .35, 1); --out: cubic-bezier(.2, .8, .2, 1);
    position: relative; width: 100%; aspect-ratio: 360 / 220; isolation: isolate;
  }
  .art > svg:not(.orbit) { position: relative; width: 100%; height: 100%; overflow: visible; }
  /* lowest specificity (scoped *): per-element origins below win */
  * { transform-box: fill-box; transform-origin: 50% 50%; }
  text { font-family: var(--font); }

  /* background orbit: a slow dashed ring with a satellite */
  .orbit { position: absolute; inset: -10% 10%; width: 80%; height: 120%; z-index: -1; opacity: .7; }
  .orbit circle { fill: none; stroke: var(--line); stroke-width: .35; }
  .o1 { stroke-dasharray: 1 2.4; }
  .o2 { opacity: .6; }
  .sat { transform-box: view-box; transform-origin: 50px 50px; animation: spin 24s linear infinite; }
  .sat circle { fill: var(--live); stroke: none; filter: drop-shadow(0 0 1.5px var(--live)); }
  @keyframes spin { to { transform: rotate(360deg); } }

  /* shared shapes */
  .dev { fill: var(--raised); stroke: var(--line); stroke-width: 1.5; }
  .scr { fill: var(--bg); }
  .ln { fill: var(--line); }
  .ln.f { fill: color-mix(in srgb, var(--line) 70%, transparent); }
  .ln.hi { fill: color-mix(in srgb, var(--live) 70%, var(--line)); }
  .soft { fill: color-mix(in srgb, var(--live) 28%, var(--raised)); }
  .ok { fill: var(--live); }
  .no { fill: var(--danger); }
  .glass { fill: var(--surface); stroke: var(--line); stroke-width: 1.2; filter: drop-shadow(0 6px 10px rgb(0 0 0 / .25)); }
  .card { fill: var(--surface); stroke: color-mix(in srgb, var(--live) 60%, var(--line)); stroke-width: 1.2; }
  .chipbg { fill: var(--live); }
  .chiptx { fill: var(--accent-text); font-size: 8.5px; font-weight: 600; }
  .cur { fill: var(--text); stroke: var(--bg); stroke-width: 1.2; stroke-linejoin: round; }
  .tap { fill: none; stroke: var(--live); stroke-width: 2; opacity: 0; }
  .bar { fill: var(--live); transform-origin: 50% 100%; animation: eq .8s var(--io) infinite alternate; }
  .bar.b1 { animation-delay: -.3s; } .bar.b2 { animation-delay: -.55s; } .bar.b3 { animation-delay: -.15s; }
  @keyframes eq { from { transform: scaleY(.25); } to { transform: scaleY(1); } }
  .rip { fill: none; stroke: var(--live); stroke-width: 1.5; opacity: 0; animation: rip 1.5s var(--out) infinite; }
  .rip.r2 { animation-delay: .5s; } .rip.r3 { animation-delay: 1s; }
  @keyframes rip { from { transform: scale(.75); opacity: .7; } to { transform: scale(2.1); opacity: 0; } }

  /* ---- 0: calls & texts ---- */
  .s0-phone { animation: s0-ring var(--T) linear infinite; }
  @keyframes s0-ring {
    0%, 30%, 100% { transform: rotate(0); }
    3%, 11%, 19% { transform: rotate(-5deg); } 7%, 15%, 23% { transform: rotate(5deg); } 27% { transform: rotate(0); }
  }
  .art:not(.still) .ripples { animation: s0-rips var(--T) linear infinite; }
  @keyframes s0-rips { 0%, 40% { opacity: 1; } 48%, 100% { opacity: 0; } }
  .s0-pill { animation: s0-pill var(--T) infinite both; }
  @keyframes s0-pill {
    0%, 12% { transform: translateY(-34px) scale(.7); opacity: 0; animation-timing-function: cubic-bezier(.34, 1.56, .64, 1); }
    24%, 92% { transform: none; opacity: 1; } 100% { transform: translateY(-10px); opacity: 0; }
  }
  .s0-no { animation: s0-no var(--T) infinite both; opacity: 0; }
  @keyframes s0-no { 0%, 44% { opacity: 1; transform: none; } 50%, 100% { opacity: 0; transform: scale(.3); } }
  .s0-cur { opacity: 0; animation: s0-cur var(--T) var(--io) infinite both; }
  @keyframes s0-cur {
    0%, 24% { transform: translate(236px, 128px); opacity: 0; } 28% { opacity: 1; transform: translate(236px, 128px); }
    40% { transform: translate(268px, 70px); opacity: 1; } 43% { transform: translate(268px, 70px) scale(.85); }
    46% { transform: translate(268px, 70px); opacity: 1; } 56%, 100% { transform: translate(276px, 96px); opacity: 0; }
  }
  .s0-tap { animation: s0-tap var(--T) var(--out) infinite both; }
  @keyframes s0-tap { 0%, 42% { opacity: 0; transform: scale(1); } 44% { opacity: .9; } 56%, 100% { opacity: 0; transform: scale(2.6); } }
  .s0-waves { animation: s0-waves var(--T) infinite both; }
  @keyframes s0-waves { 0%, 46% { opacity: 0; transform: scale(.6); } 54%, 92% { opacity: 1; transform: none; } 100% { opacity: 0; } }
  .s0-msg { animation: s0-msg var(--T) infinite both; }
  @keyframes s0-msg {
    0%, 66% { opacity: 0; transform: translateY(8px) scale(.8); animation-timing-function: cubic-bezier(.34, 1.56, .64, 1); }
    74%, 92% { opacity: 1; transform: none; } 100% { opacity: 0; }
  }
  .bubble { fill: color-mix(in srgb, var(--live) 22%, var(--surface)); stroke: color-mix(in srgb, var(--live) 45%, var(--line)); }

  /* ---- 1: copy here, paste there ---- */
  .s1-sel { fill: color-mix(in srgb, var(--live) 26%, transparent); transform-origin: 0 50%; animation: s1-sel var(--T) var(--out) infinite both; }
  @keyframes s1-sel { 0%, 4% { transform: scaleX(0); } 14%, 88% { transform: none; opacity: 1; } 100% { opacity: 0; } }
  .s1-copied { animation: s1-copied var(--T) infinite both; }
  @keyframes s1-copied {
    0%, 14% { opacity: 0; transform: scale(.6); animation-timing-function: cubic-bezier(.34, 1.56, .64, 1); }
    20%, 40% { opacity: 1; transform: none; } 46%, 100% { opacity: 0; }
  }
  .s1-clip { opacity: 0; animation: s1-clip var(--T) infinite both; }
  @keyframes s1-clip {
    0%, 20% { transform: none; opacity: 0; }
    24% { transform: translate(0, -4px) scale(1.08); opacity: 1; animation-timing-function: cubic-bezier(.3, 0, .7, .4); }
    34% { transform: translate(72px, -46px) scale(1.15) rotate(-6deg); opacity: 1; animation-timing-function: cubic-bezier(.3, .6, .4, 1); }
    46% { transform: translate(140px, 4px) scale(.9); opacity: 1; }
    52%, 100% { transform: translate(140px, 4px) scale(.6); opacity: 0; }
  }
  .s1-paste { transform-origin: 0 50%; animation: s1-paste var(--T) var(--out) infinite both; }
  @keyframes s1-paste { 0%, 46% { transform: scaleX(0); } 56%, 92% { transform: none; opacity: 1; } 100% { opacity: 0; } }
  .s1-caret { fill: var(--live); animation: s1-caret var(--T) steps(1) infinite both; }
  @keyframes s1-caret { 0%, 56% { opacity: 0; } 60%, 70%, 80%, 90% { opacity: 1; } 65%, 75%, 85%, 95% { opacity: 0; } }
  .doc { fill: var(--surface); stroke: color-mix(in srgb, var(--live) 60%, var(--line)); stroke-width: 1.4; }
  .fold { fill: none; stroke: color-mix(in srgb, var(--live) 60%, var(--line)); stroke-width: 1.4; stroke-linejoin: round; }
  .s1-file { animation: s1-file var(--T) infinite both; }
  @keyframes s1-file {
    0%, 58% { transform: translateY(-96px) rotate(-12deg); opacity: 0; animation-timing-function: cubic-bezier(.5, 0, .9, .5); }
    60% { opacity: 1; } 68% { transform: translateY(0) rotate(0); animation-timing-function: cubic-bezier(.34, 1.56, .64, 1); }
    71% { transform: translateY(-5px) scale(1.03); } 74%, 92% { transform: none; opacity: 1; } 100% { opacity: 0; }
  }
  .okbg { fill: var(--live); }
  .tick { fill: none; stroke: var(--accent-text); stroke-width: 1.8; stroke-linecap: round; stroke-linejoin: round; }
  .s1-ok { animation: s1-ok var(--T) infinite both; }
  @keyframes s1-ok { 0%, 74% { opacity: 0; transform: scale(.2); animation-timing-function: cubic-bezier(.34, 1.56, .64, 1); } 80%, 92% { opacity: 1; transform: none; } 100% { opacity: 0; } }

  /* ---- 2: never lose your phone ---- */
  .s2-phone { animation: s2-wig 1.5s linear infinite; }
  @keyframes s2-wig { 0%, 40%, 100% { transform: rotate(0); } 6%, 18%, 30% { transform: rotate(-4deg); } 12%, 24%, 36% { transform: rotate(4deg); } }
  .s2-glow { fill: color-mix(in srgb, var(--live) 26%, transparent); animation: s2-glow 1.5s var(--out) infinite; }
  @keyframes s2-glow { 0% { transform: scale(.8); opacity: .4; } 30% { transform: scale(1.15); opacity: 1; } 100% { transform: scale(.8); opacity: .4; } }
  .bell { fill: var(--live); }
  .trk { fill: none; stroke: var(--line); stroke-width: 5; }
  .lvl { fill: none; stroke: var(--live); stroke-width: 5; stroke-linecap: round; stroke-dasharray: 100; transform: rotate(-90deg); }
  .lvl.l0 { stroke-dashoffset: 28; animation: lv0 var(--T) var(--out) infinite both; }
  .lvl.l1 { stroke-dashoffset: 12; animation: lv1 var(--T) var(--out) infinite both; }
  .lvl.l2 { stroke-dashoffset: 46; stroke: var(--warn); animation: lv2 var(--T) var(--out) infinite both; }
  @keyframes lv0 { 0%, 8% { stroke-dashoffset: 100; } 38%, 100% { stroke-dashoffset: 28; } }
  @keyframes lv1 { 0%, 14% { stroke-dashoffset: 100; } 44%, 100% { stroke-dashoffset: 12; } }
  @keyframes lv2 { 0%, 20% { stroke-dashoffset: 100; } 50%, 100% { stroke-dashoffset: 46; } }
  .batt { animation: s2-batt var(--T) infinite both; }
  @keyframes s2-batt { 0%, 4% { opacity: 0; transform: scale(.7); animation-timing-function: cubic-bezier(.34, 1.56, .64, 1); } 14%, 94% { opacity: 1; transform: none; } 100% { opacity: 0; } }
  .pct { fill: var(--text); font-size: 10px; font-weight: 600; }
  .nm { fill: var(--muted); font-size: 9px; }
  .pinbg { fill: var(--live); }
  .where { fill: var(--text); font-size: 10px; font-weight: 500; }
  .s2-where { animation: s2-where var(--T) infinite both; }
  @keyframes s2-where { 0%, 52% { opacity: 0; transform: translateY(10px) scale(.85); animation-timing-function: cubic-bezier(.34, 1.56, .64, 1); } 62%, 94% { opacity: 1; transform: none; } 100% { opacity: 0; } }

  /* ---- 3: use one PC from another ---- */
  .ghost { fill: none; stroke: var(--line); stroke-width: 1.2; stroke-dasharray: 3 3; }
  .tbar { fill: color-mix(in srgb, var(--live) 30%, var(--raised)); }
  .link { fill: none; stroke: color-mix(in srgb, var(--live) 55%, transparent); stroke-width: 1.5; stroke-dasharray: 2 5; stroke-linecap: round; animation: dash 1.2s linear infinite; }
  @keyframes dash { to { stroke-dashoffset: -14; } }
  .s3-win {
    transform: translate(190px, 13px) scale(1.62, 1.555);
    animation: s3-win var(--T) infinite both;
  }
  @keyframes s3-win {
    0%, 6% { transform: none; }
    16% { transform: translate(0, -8px) scale(1.08); animation-timing-function: cubic-bezier(.65, 0, .35, 1); }
    40% { transform: translate(190px, 8px) scale(1.04); animation-timing-function: cubic-bezier(.2, .8, .2, 1); }
    48% { transform: translate(190px, 13px) scale(1); }
    56% { transform: translate(190px, 13px) scale(1); animation-timing-function: cubic-bezier(.34, 1.56, .64, 1); }
    68%, 92% { transform: translate(190px, 13px) scale(1.62, 1.555); opacity: 1; }
    100% { transform: translate(190px, 13px) scale(1.62, 1.555); opacity: 0; }
  }
  .s3-cur { opacity: 0; animation: s3-cur var(--T) var(--io) infinite both; }
  @keyframes s3-cur {
    0%, 68% { transform: translate(300px, 120px); opacity: 0; } 72% { opacity: 1; }
    82% { transform: translate(250px, 90px); opacity: 1; } 92% { transform: translate(272px, 108px); opacity: 1; } 100% { opacity: 0; transform: translate(272px, 108px); }
  }
  .s3-fps { animation: s3-fps var(--T) infinite both; }
  @keyframes s3-fps { 0%, 62% { opacity: 0; transform: scale(.4); animation-timing-function: cubic-bezier(.34, 1.56, .64, 1); } 70%, 94% { opacity: 1; transform: none; } 100% { opacity: 0; } }

  /* ---- 4: music & calls, quietly ---- */
  .faux { fill: var(--surface); stroke: var(--line); stroke-width: 1; opacity: .7; }
  .s4-bar { fill: var(--muted); opacity: 0; animation: s4-bar var(--T) infinite both; }
  @keyframes s4-bar { 0%, 12% { opacity: .9; transform: none; } 16%, 84% { opacity: 0; transform: scaleX(2); } 90%, 100% { opacity: .9; transform: none; } }
  .island { fill: #0b0b0e; stroke: color-mix(in srgb, var(--line) 70%, #000); stroke-width: 1; filter: drop-shadow(0 8px 14px rgb(0 0 0 / .35)); }
  .il { fill: #fafafa; opacity: .92; }
  .il.f { fill: #a1a1aa; opacity: 1; }
  .ilive { fill: #34d399; transform-origin: 0 50%; }
  .s4-isl { transform-origin: 50% 0; animation: s4-isl var(--T) infinite both; }
  @keyframes s4-isl {
    0%, 13% { transform: scale(.36, .12); opacity: 0; animation-timing-function: cubic-bezier(.34, 1.56, .64, 1); }
    15% { opacity: 1; } 26%, 82% { transform: none; opacity: 1; animation-timing-function: cubic-bezier(.65, 0, .35, 1); }
    90%, 100% { transform: scale(.36, .12); opacity: 0; }
  }
  .s4-music { animation: s4-music var(--T) infinite both; }
  @keyframes s4-music { 0%, 50% { opacity: 1; transform: none; } 54%, 100% { opacity: 0; transform: translateY(-4px); } }
  .s4-prog { animation: s4-prog var(--T) linear infinite both; transform: scaleX(.45); }
  @keyframes s4-prog { 0% { transform: scaleX(.15); } 100% { transform: scaleX(.7); } }
  .s4-call { opacity: 0; animation: s4-call var(--T) infinite both; }
  @keyframes s4-call { 0%, 52% { opacity: 0; transform: translateY(5px); } 57%, 100% { opacity: 1; transform: none; } }
  .s4-cur { opacity: 0; animation: s4-cur var(--T) var(--io) infinite both; }
  @keyframes s4-cur {
    0% { transform: translate(250px, 150px); opacity: 0; } 3% { opacity: 1; }
    12% { transform: translate(196px, 32px); opacity: 1; } 24% { transform: translate(196px, 36px); opacity: 1; }
    32%, 100% { transform: translate(215px, 120px); opacity: 0; }
  }
  .s4-call .ok { animation: s4-ok 1s var(--out) infinite; }
  @keyframes s4-ok { 0%, 100% { transform: none; } 50% { transform: scale(1.18); } }

  /* ---- 5: one tap for everything ---- */
  .mag { fill: none; stroke: var(--muted); stroke-width: 1.6; stroke-linecap: round; }
  .typed { fill: var(--text); font-size: 12px; font-weight: 500; }
  .s5-cover { fill: var(--surface); transform-origin: 100% 50%; animation: s5-type var(--T) steps(9, end) infinite both; transform: scaleX(0); }
  @keyframes s5-type { 0%, 3% { transform: scaleX(1); } 22%, 100% { transform: scaleX(0); } }
  .s5-caret { fill: var(--live); animation: s5-caret var(--T) steps(9, end) infinite both; transform: translateX(57px); }
  @keyframes s5-caret { 0%, 3% { transform: none; } 22%, 100% { transform: translateX(57px); } }
  .kbdbg { fill: var(--raised); stroke: var(--line); }
  .kbdtx { fill: var(--muted); font-size: 9px; font-weight: 600; }
  .tile { fill: var(--surface); stroke: var(--line); stroke-width: 1.4; }
  .moon { fill: var(--live); }
  .tilet { fill: var(--text); font-size: 12px; font-weight: 600; }
  .s5-tile { animation: s5-tile var(--T) infinite both; }
  @keyframes s5-tile {
    0%, 25% { transform: none; } 28% { transform: scale(.92); animation-timing-function: cubic-bezier(.34, 1.56, .64, 1); } 34%, 100% { transform: none; }
  }
  .s5-ring { fill: none; stroke: var(--live); stroke-width: 2.5; opacity: 0; animation: s5-ring var(--T) var(--out) infinite both; }
  @keyframes s5-ring { 0%, 27% { opacity: 0; transform: scale(.96); } 31% { opacity: 1; } 46%, 100% { opacity: 0; transform: scale(1.12); } }
  .rowbg { fill: var(--surface); stroke: var(--line); stroke-width: 1.2; }
  .glyph { fill: var(--muted); }
  .rown { fill: var(--text); font-size: 11px; font-weight: 500; }
  .stdot { fill: var(--live); }
  .stx { fill: var(--live); font-size: 10px; font-weight: 600; }
  .row { opacity: .5; animation: s5-row var(--T) infinite both; }
  .row.r1 { animation-delay: .4s; } .row.r2 { animation-delay: .8s; }
  @keyframes s5-row { 0%, 34% { opacity: 1; } 44%, 92% { opacity: .5; } 100% { opacity: 1; } }
  .row .st { animation: s5-st var(--T) infinite both; }
  .row.r1 .st { animation-delay: .4s; } .row.r2 .st { animation-delay: .8s; }
  @keyframes s5-st { 0%, 34% { opacity: 0; transform: translateX(-6px); animation-timing-function: cubic-bezier(.34, 1.56, .64, 1); } 40%, 94% { opacity: 1; transform: none; } 100% { opacity: 0; } }

  /* shared by scenes 6+: lucide glyphs (colour = currentColor), round buttons, small chip text */
  .gl { color: var(--muted); }
  .gl2 { color: var(--live); }
  .gon { color: var(--accent-text); }
  .glyp { fill: none; stroke: currentColor; stroke-width: 2; stroke-linecap: round; stroke-linejoin: round; }
  .moonp { fill: var(--live); }
  .btnc { fill: var(--raised); stroke: var(--line); stroke-width: 1.2; }
  .chip2 { fill: var(--text); font-size: 8.5px; font-weight: 600; }
  .warnbg { fill: var(--warn); }

  /* ---- 6: phone notifications on your PC ---- */
  .ncard { fill: var(--surface); stroke: var(--line); stroke-width: 1; }
  .adot.a0 { fill: var(--live); } .adot.a1 { fill: var(--warn); } .adot.a2 { fill: var(--bad); }
  .s6-p.p0 { animation: s6-p0 var(--T) infinite both; }
  .s6-p.p1 { animation: s6-p1 var(--T) infinite both; }
  .s6-p.p2 { animation: s6-p2 var(--T) infinite both; }
  @keyframes s6-p0 {
    0%, 4% { opacity: 0; transform: scale(.6); animation-timing-function: cubic-bezier(.34, 1.56, .64, 1); }
    9%, 54% { opacity: 1; transform: none; } 58%, 100% { opacity: 0; transform: scale(.5); }
  }
  @keyframes s6-p1 {
    0%, 14% { opacity: 0; transform: scale(.6); animation-timing-function: cubic-bezier(.34, 1.56, .64, 1); }
    19%, 58% { opacity: 1; transform: none; animation-timing-function: cubic-bezier(.65, 0, .35, 1); }
    64%, 94% { opacity: 1; transform: translateY(-19px); } 100% { opacity: 0; transform: translateY(-19px); }
  }
  @keyframes s6-p2 {
    0%, 24% { opacity: 0; transform: scale(.6); animation-timing-function: cubic-bezier(.34, 1.56, .64, 1); }
    29%, 58% { opacity: 1; transform: none; animation-timing-function: cubic-bezier(.65, 0, .35, 1); }
    64%, 94% { opacity: 1; transform: translateY(-19px); } 100% { opacity: 0; transform: translateY(-19px); }
  }
  .s6-c.c0 { animation: s6-c0 var(--T) infinite both; }
  .s6-c.c1 { animation: s6-c1 var(--T) infinite both; }
  .s6-c.c2 { animation: s6-c2 var(--T) infinite both; }
  @keyframes s6-c0 {
    0%, 8% { opacity: 0; transform: translate(-176px, 8px) scale(.35); animation-timing-function: cubic-bezier(.2, .8, .2, 1); }
    10% { opacity: 1; } 17%, 48% { opacity: 1; transform: none; }
    54% { opacity: .5; transform: translateX(36px); } 58%, 100% { opacity: 0; transform: translateX(44px); }
  }
  @keyframes s6-c1 {
    0%, 18% { opacity: 0; transform: translate(-176px, 5px) scale(.35); animation-timing-function: cubic-bezier(.2, .8, .2, 1); }
    20% { opacity: 1; } 27%, 58% { opacity: 1; transform: none; animation-timing-function: cubic-bezier(.65, 0, .35, 1); }
    64%, 94% { opacity: 1; transform: translateY(-22px); } 100% { opacity: 0; transform: translateY(-22px); }
  }
  @keyframes s6-c2 {
    0%, 28% { opacity: 0; transform: translate(-176px, 2px) scale(.35); animation-timing-function: cubic-bezier(.2, .8, .2, 1); }
    30% { opacity: 1; } 37%, 58% { opacity: 1; transform: none; animation-timing-function: cubic-bezier(.65, 0, .35, 1); }
    64%, 94% { opacity: 1; transform: translateY(-22px); } 100% { opacity: 0; transform: translateY(-22px); }
  }
  .s6-cur { opacity: 0; animation: s6-cur var(--T) var(--io) infinite both; }
  @keyframes s6-cur {
    0%, 36% { transform: translate(300px, 132px); opacity: 0; } 40% { transform: translate(296px, 126px); opacity: 1; }
    46% { transform: translate(236px, 62px); } 48% { transform: translate(236px, 62px) scale(.88); }
    54% { transform: translate(272px, 62px) scale(.88); opacity: 1; } 57% { transform: translate(274px, 64px); opacity: 1; }
    64%, 100% { transform: translate(286px, 92px); opacity: 0; }
  }
  .s6-hush { fill: var(--bg); opacity: 0; animation: s6-hush var(--T) infinite both; }
  @keyframes s6-hush { 0%, 70% { opacity: 0; } 76%, 94% { opacity: .45; } 100% { opacity: 0; } }
  .dndtx { fill: var(--text); font-size: 8px; font-weight: 600; }
  .s6-dnd { animation: s6-dnd var(--T) infinite both; }
  @keyframes s6-dnd {
    0%, 70% { opacity: 0; transform: scale(.5); animation-timing-function: cubic-bezier(.34, 1.56, .64, 1); }
    77%, 94% { opacity: 1; transform: none; } 100% { opacity: 0; }
  }

  /* ---- 7: your phone is a trackpad ---- */
  .padtx { fill: var(--muted); font-size: 7px; font-weight: 500; }
  .pad { fill: color-mix(in srgb, var(--live) 6%, var(--surface)); stroke: var(--line); stroke-width: 1; stroke-dasharray: 2 3; }
  .kbp { fill: var(--raised); }
  .key { fill: var(--surface); stroke: var(--line); stroke-width: .6; }
  .s7-kb { animation: s7-kb var(--T) infinite both; }
  @keyframes s7-kb {
    0%, 42% { opacity: 0; transform: translateY(14px); animation-timing-function: cubic-bezier(.2, .8, .2, 1); }
    50%, 94% { opacity: 1; transform: none; } 100% { opacity: 0; }
  }
  .s7-k { fill: var(--live); opacity: 0; animation: s7-k var(--T) infinite both; }
  .s7-k.k1 { animation-delay: .27s; } .s7-k.k2 { animation-delay: .54s; } .s7-k.k3 { animation-delay: .81s; } .s7-k.k4 { animation-delay: 1.08s; }
  @keyframes s7-k { 0%, 53% { opacity: 0; } 54% { opacity: .9; } 60%, 100% { opacity: 0; } }
  .s7-dot { fill: color-mix(in srgb, var(--live) 40%, transparent); stroke: var(--live); stroke-width: 1.5; opacity: 0; animation: s7-dot var(--T) var(--io) infinite both; }
  @keyframes s7-dot {
    0% { transform: translate(62px, 104px); opacity: 0; } 4% { transform: translate(62px, 104px); opacity: 1; }
    16% { transform: translate(84px, 90px); } 28% { transform: translate(78px, 70px); }
    38% { transform: translate(60px, 80px); } 40% { transform: translate(60px, 80px) scale(.7); }
    42% { transform: translate(60px, 80px); opacity: 1; } 47%, 100% { transform: translate(60px, 80px); opacity: 0; }
  }
  .s7-trail { fill: var(--live); opacity: 0; animation: s7-trail var(--T) var(--io) infinite both; }
  .s7-trail.t1 { animation-delay: .06s; } .s7-trail.t2 { animation-delay: .12s; } .s7-trail.t3 { animation-delay: .18s; }
  @keyframes s7-trail {
    0% { transform: translate(62px, 104px); opacity: 0; } 4% { transform: translate(62px, 104px); opacity: .3; }
    16% { transform: translate(84px, 90px); } 28% { transform: translate(78px, 70px); } 35% { opacity: .3; }
    38%, 100% { transform: translate(60px, 80px); opacity: 0; }
  }
  .s7-cur { opacity: 0; animation: s7-cur var(--T) var(--io) infinite both; }
  @keyframes s7-cur {
    0% { transform: translate(209px, 122px); opacity: 0; } 4% { transform: translate(209px, 122px); opacity: 1; }
    16% { transform: translate(284px, 94px); } 28% { transform: translate(263px, 54px); }
    38% { transform: translate(202px, 78px); } 40% { transform: translate(202px, 78px) scale(.85); }
    42% { transform: translate(202px, 78px); } 50%, 92% { transform: translate(300px, 112px); opacity: 1; }
    100% { transform: translate(300px, 112px); opacity: 0; }
  }
  .s7-tap { animation: s7-tap var(--T) var(--out) infinite both; }
  @keyframes s7-tap { 0%, 39% { opacity: 0; transform: scale(1); } 41% { opacity: .9; } 54%, 100% { opacity: 0; transform: scale(2.6); } }
  .s7-tx { fill: var(--text); font-size: 10.5px; font-weight: 500; }
  .s7-cover { fill: var(--surface); transform-origin: 100% 50%; transform: scaleX(0); animation: s7-type var(--T) steps(16, end) infinite both; }
  @keyframes s7-type { 0%, 52% { transform: scaleX(1); } 82%, 100% { transform: scaleX(0); } }

  /* ---- 8: wake, lock, sleep ---- */
  .s8-tap { animation: s8-tap var(--T) var(--out) infinite both; }
  .s8-tap.t1 { animation-delay: 1.17s; } .s8-tap.t2 { animation-delay: 2.34s; }
  @keyframes s8-tap { 0%, 4% { opacity: 0; transform: scale(1); } 6% { opacity: .9; } 18%, 100% { opacity: 0; transform: scale(2.1); } }
  .s8-pulse { fill: var(--live); filter: drop-shadow(0 0 3px var(--live)); opacity: 0; }
  .s8-pulse.p0 { animation: s8-p0 var(--T) var(--io) infinite both; }
  .s8-pulse.p1 { animation: s8-p1 var(--T) var(--io) infinite both; }
  .s8-pulse.p2 { animation: s8-p2 var(--T) var(--io) infinite both; }
  @keyframes s8-p0 {
    0%, 6% { transform: translate(60px, 82px); opacity: 0; } 8% { transform: translate(60px, 82px); opacity: 1; }
    20% { transform: translate(188px, 48px); opacity: 1; } 25%, 100% { transform: translate(188px, 48px) scale(3); opacity: 0; }
  }
  @keyframes s8-p1 {
    0%, 32% { transform: translate(60px, 110px); opacity: 0; } 34% { transform: translate(60px, 110px); opacity: 1; }
    46% { transform: translate(300px, 92px); opacity: 1; } 51%, 100% { transform: translate(300px, 92px) scale(3); opacity: 0; }
  }
  @keyframes s8-p2 {
    0%, 58% { transform: translate(60px, 138px); opacity: 0; } 60% { transform: translate(60px, 138px); opacity: 1; }
    70% { transform: translate(196px, 163px); opacity: 1; } 75%, 100% { transform: translate(196px, 163px) scale(3); opacity: 0; }
  }
  .s8-glow { fill: var(--live); filter: blur(9px); opacity: .18; animation: s8-glow var(--T) infinite both; }
  @keyframes s8-glow { 0%, 20% { opacity: 0; } 25% { opacity: .6; } 42%, 94% { opacity: .18; } 100% { opacity: 0; } }
  .s8-off { fill: #000; opacity: 0; animation: s8-off var(--T) infinite both; }
  @keyframes s8-off { 0%, 20% { opacity: .82; } 27%, 94% { opacity: 0; } 100% { opacity: .82; } }
  .s8-dim { fill: #000; }
  .s8-dim.d2 { opacity: .4; animation: s8-d2 var(--T) infinite both; }
  @keyframes s8-d2 { 0%, 47% { opacity: 0; } 52%, 94% { opacity: .4; } 100% { opacity: 0; } }
  .s8-dim.d3 { opacity: .7; animation: s8-d3 var(--T) infinite both; }
  @keyframes s8-d3 { 0%, 71% { opacity: 0; } 79%, 94% { opacity: .7; } 100% { opacity: 0; } }
  .lockb { fill: var(--live); }
  .shk { fill: none; stroke: var(--live); stroke-width: 2.2; stroke-linecap: round; }
  .s8-lock { animation: s8-lock var(--T) infinite both; }
  @keyframes s8-lock {
    0%, 46% { opacity: 0; transform: scale(.4); animation-timing-function: cubic-bezier(.34, 1.56, .64, 1); }
    51% { opacity: 1; transform: none; } 55% { transform: scale(1.1); } 58%, 94% { opacity: 1; transform: none; } 100% { opacity: 0; }
  }
  .s8-shk { animation: s8-shk var(--T) infinite both; }
  @keyframes s8-shk { 0%, 52% { transform: translateY(-3.5px); animation-timing-function: cubic-bezier(.5, 0, .9, .5); } 55%, 100% { transform: none; } }
  .zz { fill: var(--live); font-weight: 700; animation: s8-z 1.5s ease-out infinite; }
  .zz.z0 { font-size: 8px; } .zz.z1 { font-size: 9.5px; animation-delay: .5s; } .zz.z2 { font-size: 11px; animation-delay: 1s; }
  @keyframes s8-z { 0% { transform: translate(-2px, 3px); opacity: 0; } 30% { opacity: 1; } 100% { transform: translate(2px, -5px); opacity: 0; } }
  .s8-zz { animation: s8-zz var(--T) infinite both; }
  @keyframes s8-zz { 0%, 76% { opacity: 0; } 82%, 94% { opacity: 1; } 100% { opacity: 0; } }
  .s8-chip { animation: s8-chip var(--T) infinite both; }
  @keyframes s8-chip {
    0%, 56% { opacity: 0; transform: translateY(6px) scale(.85); animation-timing-function: cubic-bezier(.34, 1.56, .64, 1); }
    63%, 94% { opacity: 1; transform: none; } 100% { opacity: 0; }
  }

  /* ---- 9: every battery at a glance (one ring per device, staggered by --k) ---- */
  .s9-b { animation: s9-b var(--T) infinite both; animation-delay: calc(var(--k) * .16s); }
  @keyframes s9-b {
    0%, 4% { opacity: 0; transform: scale(.7); animation-timing-function: cubic-bezier(.34, 1.56, .64, 1); }
    14%, 94% { opacity: 1; transform: none; } 100% { opacity: 0; }
  }
  .s9-lv { stroke-dashoffset: var(--off); animation: s9-lv var(--T) var(--out) infinite both; animation-delay: calc(var(--k) * .16s); }
  @keyframes s9-lv { 0%, 8% { stroke-dashoffset: 100; } 38%, 100% { stroke-dashoffset: var(--off); } }
  .s9-warn { stroke: var(--warn); animation: s9-lv var(--T) var(--out) infinite both, s9-warn var(--T) infinite both; animation-delay: calc(var(--k) * .16s); }
  @keyframes s9-warn { 0%, 40% { opacity: 0; } 48%, 100% { opacity: 1; } }
  .s9-wig { animation: s9-wig var(--T) linear infinite both; }
  @keyframes s9-wig {
    0%, 64% { transform: rotate(0); } 67%, 73%, 79%, 85% { transform: rotate(-9deg); } 70%, 76%, 82% { transform: rotate(9deg); }
    88%, 100% { transform: rotate(0); }
  }
  .s9-rips { animation: s9-rips var(--T) infinite both; }
  @keyframes s9-rips { 0%, 64% { opacity: 0; } 68%, 90% { opacity: 1; } 96%, 100% { opacity: 0; } }
  .s9-ring { animation: s9-ring var(--T) infinite both; }
  @keyframes s9-ring {
    0%, 64% { opacity: 0; transform: scale(.5); animation-timing-function: cubic-bezier(.34, 1.56, .64, 1); }
    70%, 92% { opacity: 1; transform: none; } 98%, 100% { opacity: 0; }
  }
  .s9-low { animation: s9-low var(--T) infinite both; }
  @keyframes s9-low {
    0%, 46% { opacity: 0; transform: scale(.5); animation-timing-function: cubic-bezier(.34, 1.56, .64, 1); }
    54%, 94% { opacity: 1; transform: none; } 100% { opacity: 0; }
  }

  /* ---- 10: left something behind? ---- */
  .s10-home { fill: color-mix(in srgb, var(--live) 12%, transparent); stroke: color-mix(in srgb, var(--live) 40%, transparent); stroke-width: 1; stroke-dasharray: 3 3; }
  .s10-pin { color: var(--live); animation: s10-pin 1.6s var(--io) infinite alternate; }
  @keyframes s10-pin { from { transform: translateY(-3px); } to { transform: translateY(1px); } }
  .s10-dist { fill: none; stroke: var(--warn); stroke-width: 2; stroke-dasharray: 4 5; stroke-linecap: round; }
  .s10-clipr { transform-origin: 0 50%; animation: s10-clip var(--T) linear infinite both; }
  @keyframes s10-clip { 0%, 8% { transform: scaleX(0); } 48%, 100% { transform: none; } }
  .s10-dg { animation: s10-dg var(--T) infinite both; }
  @keyframes s10-dg { 0%, 94% { opacity: 1; } 100% { opacity: 0; } }
  .s10-m { fill: var(--muted); font-size: 9px; font-weight: 600; animation: s10-m var(--T) infinite both; }
  @keyframes s10-m { 0%, 40% { opacity: 0; } 48%, 94% { opacity: 1; } 100% { opacity: 0; } }
  .s10-ph { animation: s10-ph var(--T) linear infinite both; }
  @keyframes s10-ph {
    0% { transform: translateX(-136px); opacity: 0; } 4% { opacity: 1; } 8% { transform: translateX(-136px); }
    48%, 94% { transform: none; opacity: 1; } 100% { transform: none; opacity: 0; }
  }
  .s10-buzz { animation: s10-buzz var(--T) linear infinite both; }
  @keyframes s10-buzz {
    0%, 8% { transform: none; } 14%, 26%, 38% { transform: translateY(-3px); } 20%, 32%, 44%, 48%, 52% { transform: none; }
    54%, 58%, 62% { transform: rotate(-6deg); } 56%, 60% { transform: rotate(6deg); } 64%, 100% { transform: none; }
  }
  .s10-glow { fill: color-mix(in srgb, var(--live) 40%, transparent); animation: s10-glow var(--T) infinite both; }
  @keyframes s10-glow { 0%, 52% { opacity: 0; transform: scale(.5); } 56%, 94% { opacity: 1; transform: none; } 100% { opacity: 0; } }
  .alt { fill: var(--text); font-size: 10.5px; font-weight: 600; }
  .alts { fill: var(--muted); font-size: 8.5px; }
  .s10-alert { animation: s10-alert var(--T) infinite both; }
  @keyframes s10-alert {
    0%, 52% { opacity: 0; transform: translateY(-10px) scale(.9); animation-timing-function: cubic-bezier(.34, 1.56, .64, 1); }
    60%, 94% { opacity: 1; transform: none; } 100% { opacity: 0; }
  }

  /* ---- 11: your music, any device ---- */
  .s11-prog { fill: var(--live); transform-origin: 0 50%; transform: scaleX(.45); animation: s11-prog var(--T) linear infinite both; }
  @keyframes s11-prog { 0%, 18% { transform: scaleX(.15); } 100% { transform: scaleX(.55); } }
  .pp { fill: var(--accent-text); }
  .s11-play { opacity: 0; animation: s11-play var(--T) infinite both; }
  @keyframes s11-play { 0%, 17% { opacity: 1; } 19%, 94% { opacity: 0; } 100% { opacity: 1; } }
  .s11-pause { animation: s11-pause var(--T) infinite both; }
  @keyframes s11-pause { 0%, 17% { opacity: 0; } 19%, 94% { opacity: 1; } 100% { opacity: 0; } }
  .s11-tap { animation: s11-tap var(--T) var(--out) infinite both; }
  @keyframes s11-tap { 0%, 16% { opacity: 0; transform: scale(1); } 18% { opacity: .9; } 30%, 100% { opacity: 0; transform: scale(2.4); } }
  .s11-art { animation: s11-art var(--T) infinite both; }
  @keyframes s11-art { 0%, 19% { transform: scale(.84); animation-timing-function: cubic-bezier(.34, 1.56, .64, 1); } 28%, 94% { transform: none; } 100% { transform: scale(.84); } }
  .s11-eq { animation: s11-eq var(--T) infinite both; }
  @keyframes s11-eq { 0%, 20% { opacity: 0; } 26%, 94% { opacity: 1; } 100% { opacity: 0; } }
  .s11-vf { fill: var(--live); transform-origin: 0 50%; transform: scaleX(.8); animation: s11-vf var(--T) var(--io) infinite both; }
  @keyframes s11-vf { 0%, 56% { transform: scaleX(.4); } 72%, 92% { transform: scaleX(.8); } 100% { transform: scaleX(.4); } }
  .s11-kn { fill: var(--text); stroke: var(--bg); stroke-width: 1; animation: s11-kn var(--T) var(--io) infinite both; }
  @keyframes s11-kn { 0%, 56% { transform: translateX(-19.2px); } 72%, 92% { transform: none; } 100% { transform: translateX(-19.2px); } }
  .vpbg { fill: var(--raised); stroke: var(--line); stroke-width: 1; }
  .s11-vp { opacity: 0; animation: s11-vp var(--T) infinite both; }
  @keyframes s11-vp { 0%, 56% { opacity: 0; transform: translateX(3px); } 60%, 84% { opacity: 1; transform: none; } 90%, 100% { opacity: 0; } }
  .s11-vpf { fill: var(--live); transform-origin: 50% 100%; transform: scaleY(.8); animation: s11-vpf var(--T) var(--io) infinite both; }
  @keyframes s11-vpf { 0%, 56% { transform: scaleY(.4); } 72%, 100% { transform: scaleY(.8); } }
  .s11-out { animation: s11-out var(--T) infinite both; }
  @keyframes s11-out { 0%, 42% { transform: none; } 45% { transform: scale(1.06); } 50%, 100% { transform: none; } }
  .s11-oa { opacity: 0; animation: s11-oa var(--T) var(--io) infinite both; }
  @keyframes s11-oa { 0%, 42% { opacity: 1; transform: none; } 48%, 94% { opacity: 0; transform: translateY(-6px); } 100% { opacity: 1; transform: none; } }
  .s11-ob { animation: s11-ob var(--T) var(--io) infinite both; }
  @keyframes s11-ob { 0%, 42% { opacity: 0; transform: translateY(6px); } 48%, 94% { opacity: 1; transform: none; } 100% { opacity: 0; transform: translateY(6px); } }
  .s11-cur { opacity: 0; animation: s11-cur var(--T) var(--io) infinite both; }
  @keyframes s11-cur {
    0% { transform: translate(150px, 140px); opacity: 0; } 4% { transform: translate(146px, 136px); opacity: 1; }
    14% { transform: translate(80px, 118px); } 16% { transform: translate(80px, 118px) scale(.85); } 19% { transform: translate(80px, 118px); }
    52% { transform: translate(143px, 118px); } 56% { transform: translate(143px, 118px) scale(.85); }
    72% { transform: translate(162px, 118px) scale(.85); } 75% { transform: translate(162px, 118px); opacity: 1; }
    84%, 100% { transform: translate(172px, 134px); opacity: 0; }
  }

  /* ---- 12: phones talk to each other ---- */
  .qoff { fill: var(--raised); stroke: var(--line); stroke-width: 1; }
  .qon { fill: var(--live); }
  .qtx { fill: var(--text); font-size: 8.5px; font-weight: 600; }
  .qtx.on { fill: var(--accent-text); }
  .badge { fill: var(--surface); stroke: var(--line); stroke-width: 1.2; }
  .s12-on { animation-duration: var(--T); animation-iteration-count: infinite; animation-fill-mode: both; }
  .s12-on.a0 { animation-name: s12-a0; } .s12-on.a1 { animation-name: s12-a1; } .s12-on.a2 { animation-name: s12-a2; }
  .s12-on.b0 { animation-name: s12-b0; } .s12-on.b1 { animation-name: s12-b1; } .s12-on.b2 { animation-name: s12-b2; }
  @keyframes s12-a0 { 0%, 10% { opacity: 0; } 13%, 94% { opacity: 1; } 100% { opacity: 0; } }
  @keyframes s12-a1 { 0%, 34% { opacity: 0; } 37%, 94% { opacity: 1; } 100% { opacity: 0; } }
  @keyframes s12-a2 { 0%, 58% { opacity: 0; } 61%, 94% { opacity: 1; } 100% { opacity: 0; } }
  @keyframes s12-b0 { 0%, 22% { opacity: 0; transform: scale(.92); animation-timing-function: cubic-bezier(.34, 1.56, .64, 1); } 26%, 94% { opacity: 1; transform: none; } 100% { opacity: 0; } }
  @keyframes s12-b1 { 0%, 46% { opacity: 0; transform: scale(.92); animation-timing-function: cubic-bezier(.34, 1.56, .64, 1); } 50%, 94% { opacity: 1; transform: none; } 100% { opacity: 0; } }
  @keyframes s12-b2 { 0%, 70% { opacity: 0; transform: scale(.92); animation-timing-function: cubic-bezier(.34, 1.56, .64, 1); } 74%, 94% { opacity: 1; transform: none; } 100% { opacity: 0; } }
  .s12-tap { animation: s12-tap var(--T) var(--out) infinite both; }
  .s12-tap.t1, .s12-pulse.p1 { animation-delay: 1.08s; } .s12-tap.t2, .s12-pulse.p2 { animation-delay: 2.16s; }
  @keyframes s12-tap { 0%, 8% { opacity: 0; transform: scale(1); } 10% { opacity: .9; } 22%, 100% { opacity: 0; transform: scale(2.4); } }
  .s12-pulse { fill: var(--live); filter: drop-shadow(0 0 3px var(--live)); opacity: 0; animation: s12-pulse var(--T) var(--io) infinite both; }
  @keyframes s12-pulse {
    0%, 12% { transform: translate(150px, 108px); opacity: 0; } 14% { transform: translate(150px, 108px); opacity: 1; }
    22% { transform: translate(210px, 108px); opacity: 1; } 25%, 100% { transform: translate(210px, 108px); opacity: 0; }
  }

  /* ---- 13: your PC in your pocket ---- */
  .ptitle { fill: var(--text); font-size: 9px; font-weight: 600; }
  .mini { fill: color-mix(in srgb, var(--live) 8%, var(--raised)); stroke: var(--line); stroke-width: .8; }
  .card.thin { stroke-width: .7; }
  .btnoff { fill: color-mix(in srgb, var(--live) 28%, var(--raised)); }
  .s13-on { animation: s13-on var(--T) infinite both; }
  @keyframes s13-on { 0%, 32% { opacity: 0; } 35%, 94% { opacity: 1; } 100% { opacity: 0; } }
  .s13-knob { transform: translateX(25px); animation: s13-knob var(--T) var(--io) infinite both; }
  @keyframes s13-knob { 0%, 10% { transform: none; } 16%, 94% { transform: translateX(25px); } 100% { transform: none; } }
  .s13-fin { fill: color-mix(in srgb, var(--live) 40%, transparent); stroke: var(--live); stroke-width: 1.4; opacity: 0; animation: s13-fin var(--T) var(--io) infinite both; }
  @keyframes s13-fin {
    0% { transform: translate(96px, 176px); opacity: 0; } 4% { transform: translate(92px, 168px); opacity: 1; }
    9% { transform: translate(90px, 159px); } 11% { transform: translate(90px, 159px) scale(.7); } 13% { transform: translate(90px, 159px); }
    28% { transform: translate(87.7px, 87px); } 31% { transform: translate(87.7px, 87px) scale(.7); } 34% { transform: translate(87.7px, 87px); }
    52% { transform: translate(62px, 69.5px); } 55% { transform: translate(62px, 69.5px) scale(.8); }
    70% { transform: translate(68px, 72.5px) scale(.8); opacity: 1; } 73% { transform: translate(68px, 72.5px); opacity: 1; }
    80%, 100% { transform: translate(72px, 80px); opacity: 0; }
  }
  .s13-cur { opacity: 0; animation: s13-cur var(--T) var(--io) infinite both; }
  @keyframes s13-cur {
    0%, 20% { transform: translate(312px, 126px); opacity: 0; } 23% { transform: translate(306px, 122px); opacity: 1; }
    28% { transform: translate(277px, 105px); } 31% { transform: translate(277px, 105px) scale(.85); } 34% { transform: translate(277px, 105px); }
    52% { transform: translate(205px, 56px); } 55% { transform: translate(205px, 56px) scale(.85); }
    70% { transform: translate(221.6px, 64.2px) scale(.85); opacity: 1; } 73% { transform: translate(221.6px, 64.2px); opacity: 1; }
    80%, 100% { transform: translate(232px, 80px); opacity: 0; }
  }
  .s13-tap { animation: s13-tap var(--T) var(--out) infinite both; }
  @keyframes s13-tap { 0%, 30% { opacity: 0; transform: scale(1); } 32% { opacity: .9; } 44%, 100% { opacity: 0; transform: scale(2.6); } }
  .s13-win { animation: s13-win var(--T) var(--io) infinite both; }
  @keyframes s13-win { 0%, 55% { transform: none; } 70%, 92% { transform: translate(16.6px, 8.2px); } 100% { transform: none; } }
  .s13-mwin { animation: s13-mwin var(--T) var(--io) infinite both; }
  @keyframes s13-mwin { 0%, 55% { transform: none; } 70%, 92% { transform: translate(6px, 3px); } 100% { transform: none; } }

  /* ---- 14: connects any way it can ---- */
  .p14 { fill: none; stroke: var(--line); stroke-width: 1.5; stroke-dasharray: 2 5; stroke-linecap: round; }
  .p14on { fill: none; stroke: var(--live); stroke-width: 2; stroke-dasharray: 2 5; stroke-linecap: round; opacity: .55; }
  .p14on.o0 { animation: dash 1.2s linear infinite, s14-o0 var(--T) infinite both; }
  .p14on.o1 { animation: dash 1.2s linear infinite, s14-o1 var(--T) infinite both; }
  .p14on.o2 { animation: dash 1.2s linear infinite, s14-o2 var(--T) infinite both; }
  @keyframes s14-o0 { 0%, 2% { opacity: 0; } 6%, 24% { opacity: 1; } 28%, 78% { opacity: 0; } 82%, 96% { opacity: .55; } 100% { opacity: 0; } }
  @keyframes s14-o1 { 0%, 26% { opacity: 0; } 30%, 48% { opacity: 1; } 52%, 78% { opacity: 0; } 82%, 96% { opacity: .55; } 100% { opacity: 0; } }
  @keyframes s14-o2 { 0%, 52% { opacity: 0; } 56%, 76% { opacity: 1; } 82%, 96% { opacity: .55; } 100% { opacity: 0; } }
  .s14-pill { animation: s14-bump var(--T) infinite both; }
  .s14-pill.k1 { animation-delay: 1.14s; } .s14-pill.k2 { animation-delay: 2.28s; }
  @keyframes s14-bump { 0%, 4% { transform: none; } 9% { transform: scale(1.08); } 14%, 100% { transform: none; } }
  .s14-ck { animation-duration: var(--T); animation-iteration-count: infinite; animation-fill-mode: both; }
  .s14-ck.c0 { animation-name: s14-c0; } .s14-ck.c1 { animation-name: s14-c1; } .s14-ck.c2 { animation-name: s14-c2; }
  @keyframes s14-c0 { 0%, 18% { opacity: 0; transform: scale(.3); animation-timing-function: cubic-bezier(.34, 1.56, .64, 1); } 24%, 96% { opacity: 1; transform: none; } 100% { opacity: 0; } }
  @keyframes s14-c1 { 0%, 42% { opacity: 0; transform: scale(.3); animation-timing-function: cubic-bezier(.34, 1.56, .64, 1); } 48%, 96% { opacity: 1; transform: none; } 100% { opacity: 0; } }
  @keyframes s14-c2 { 0%, 68% { opacity: 0; transform: scale(.3); animation-timing-function: cubic-bezier(.34, 1.56, .64, 1); } 74%, 96% { opacity: 1; transform: none; } 100% { opacity: 0; } }
  .s14-lock { animation: s14-lock var(--T) infinite both; }
  @keyframes s14-lock {
    0%, 78% { opacity: 0; transform: translateY(6px) scale(.9); animation-timing-function: cubic-bezier(.34, 1.56, .64, 1); }
    85%, 96% { opacity: 1; transform: none; } 100% { opacity: 0; }
  }

  /* ---- phone_mirror: your phone on your PC (the phone's copy runs .15 s behind the PC's) ---- */
  .pm-ic.i0 { fill: color-mix(in srgb, var(--live) 55%, var(--raised)); }
  .pm-ic.i1 { fill: color-mix(in srgb, var(--warn) 55%, var(--raised)); }
  .pm-ic.i2 { fill: color-mix(in srgb, #6366f1 50%, var(--raised)); }
  .pm-bg { fill: var(--surface); }
  .phone_mirror-win { animation: phone_mirror-win var(--T) infinite both; }
  @keyframes phone_mirror-win {
    0%, 2% { opacity: 0; transform: scale(.86); animation-timing-function: cubic-bezier(.34, 1.56, .64, 1); }
    12%, 94% { opacity: 1; transform: none; } 100% { opacity: 0; }
  }
  .phone_mirror-open { transform-origin: 51% 17.5%; animation: phone_mirror-open var(--T) infinite both; }
  @keyframes phone_mirror-open {
    0%, 26% { opacity: 0; transform: scale(.2); animation-timing-function: cubic-bezier(.2, .8, .2, 1); }
    28% { opacity: 1; } 36%, 94% { opacity: 1; transform: none; } 100% { opacity: 0; transform: none; }
  }
  .phone_mirror-tap { animation: phone_mirror-tap var(--T) var(--out) infinite both; }
  @keyframes phone_mirror-tap { 0%, 22% { opacity: 0; transform: scale(1); } 24% { opacity: .9; } 36%, 100% { opacity: 0; transform: scale(2.4); } }
  .phone_mirror-ty { transform-origin: 0 50%; transform: scaleX(0); animation: phone_mirror-ty var(--T) steps(8, end) infinite both; }
  @keyframes phone_mirror-ty { 0%, 50% { transform: scaleX(0); opacity: 1; } 70%, 76% { transform: none; opacity: 1; } 78%, 100% { transform: none; opacity: 0; } }
  .phone_mirror-out { animation: phone_mirror-out var(--T) infinite both; }
  @keyframes phone_mirror-out {
    0%, 76% { opacity: 0; transform: translateY(6px) scale(.7); animation-timing-function: cubic-bezier(.34, 1.56, .64, 1); }
    84%, 94% { opacity: 1; transform: none; } 100% { opacity: 0; }
  }
  .phone_mirror-open.ph, .phone_mirror-tap.ph, .phone_mirror-ty.ph, .phone_mirror-out.ph { animation-delay: .15s; }
  .phone_mirror-cur { opacity: 0; animation: phone_mirror-cur var(--T) var(--io) infinite both; }
  @keyframes phone_mirror-cur {
    0%, 8% { transform: translate(196px, 140px); opacity: 0; } 11% { transform: translate(190px, 134px); opacity: 1; }
    22% { transform: translate(117px, 66px); } 24% { transform: translate(117px, 66px) scale(.85); } 27% { transform: translate(117px, 66px); }
    44% { transform: translate(117px, 133px); } 46% { transform: translate(117px, 133px) scale(.85); } 49% { transform: translate(117px, 133px); opacity: 1; }
    86% { transform: translate(117px, 133px); opacity: 1; } 94%, 100% { transform: translate(150px, 150px); opacity: 0; }
  }

  /* ---- focus: focus, everywhere at once ---- */
  .focus-t { fill: var(--text); font-size: 13px; font-weight: 650; }
  .focus-on { animation: focus-on var(--T) var(--io) infinite both; }
  @keyframes focus-on { 0%, 14% { opacity: 0; } 19%, 94% { opacity: 1; } 100% { opacity: 0; } }
  .focus-knob { fill: var(--surface); stroke: var(--line); stroke-width: 1; animation: focus-knob var(--T) var(--io) infinite both; }
  @keyframes focus-knob { 0%, 14% { transform: translateX(-14px); } 19%, 94% { transform: none; } 100% { transform: translateX(-14px); } }
  .focus-tap { animation: focus-tap var(--T) var(--out) infinite both; }
  @keyframes focus-tap { 0%, 12% { opacity: 0; transform: scale(1); } 14% { opacity: .9; } 26%, 100% { opacity: 0; transform: scale(2.2); } }
  .focus-cur { opacity: 0; animation: focus-cur var(--T) var(--io) infinite both; }
  @keyframes focus-cur {
    0% { transform: translate(262px, 90px); opacity: 0; } 4% { opacity: 1; } 12% { transform: translate(222px, 36px); }
    14% { transform: translate(222px, 36px) scale(.85); } 17% { transform: translate(222px, 36px); opacity: 1; }
    28%, 100% { transform: translate(270px, 70px); opacity: 0; }
  }
  .focus-hush { fill: var(--bg); opacity: .55; animation-duration: var(--T); animation-iteration-count: infinite; animation-fill-mode: both; }
  .focus-hush.d0 { animation-name: focus-d0; } .focus-hush.d1 { animation-name: focus-d1; } .focus-hush.d2 { animation-name: focus-d2; }
  @keyframes focus-d0 { 0%, 20% { opacity: 0; } 26%, 94% { opacity: .55; } 100% { opacity: 0; } }
  @keyframes focus-d1 { 0%, 28% { opacity: 0; } 34%, 94% { opacity: .55; } 100% { opacity: 0; } }
  @keyframes focus-d2 { 0%, 36% { opacity: 0; } 42%, 94% { opacity: .55; } 100% { opacity: 0; } }
  .focus-badge { opacity: 0; animation-duration: var(--T); animation-iteration-count: infinite; animation-fill-mode: both; }
  .focus-badge.b0 { animation-name: focus-b0; } .focus-badge.b1 { animation-name: focus-b1; } .focus-badge.b2 { animation-name: focus-b2; }
  @keyframes focus-b0 { 0%, 2% { opacity: 0; transform: scale(.3); animation-timing-function: cubic-bezier(.34, 1.56, .64, 1); } 6%, 20% { opacity: 1; transform: none; } 24%, 100% { opacity: 0; transform: scale(.3); } }
  @keyframes focus-b1 { 0%, 4% { opacity: 0; transform: scale(.3); animation-timing-function: cubic-bezier(.34, 1.56, .64, 1); } 8%, 28% { opacity: 1; transform: none; } 32%, 100% { opacity: 0; transform: scale(.3); } }
  @keyframes focus-b2 { 0%, 6% { opacity: 0; transform: scale(.3); animation-timing-function: cubic-bezier(.34, 1.56, .64, 1); } 10%, 36% { opacity: 1; transform: none; } 40%, 100% { opacity: 0; transform: scale(.3); } }
  .focus-mn { animation-duration: var(--T); animation-iteration-count: infinite; animation-fill-mode: both; }
  .focus-mn.m0 { animation-name: focus-m0; } .focus-mn.m1 { animation-name: focus-m1; } .focus-mn.m2 { animation-name: focus-m2; }
  @keyframes focus-m0 { 0%, 21% { opacity: 0; transform: scale(.3); animation-timing-function: cubic-bezier(.34, 1.56, .64, 1); } 27%, 94% { opacity: 1; transform: none; } 100% { opacity: 0; } }
  @keyframes focus-m1 { 0%, 29% { opacity: 0; transform: scale(.3); animation-timing-function: cubic-bezier(.34, 1.56, .64, 1); } 35%, 94% { opacity: 1; transform: none; } 100% { opacity: 0; } }
  @keyframes focus-m2 { 0%, 37% { opacity: 0; transform: scale(.3); animation-timing-function: cubic-bezier(.34, 1.56, .64, 1); } 43%, 94% { opacity: 1; transform: none; } 100% { opacity: 0; } }
  .focus-rips { opacity: 0; animation: focus-rips var(--T) infinite both; }
  @keyframes focus-rips { 0%, 60% { opacity: 0; } 64%, 86% { opacity: 1; } 92%, 100% { opacity: 0; } }
  .focus-allow { animation: focus-allow var(--T) infinite both; }
  @keyframes focus-allow {
    0%, 58% { opacity: 0; transform: translateY(6px) scale(.9); animation-timing-function: cubic-bezier(.34, 1.56, .64, 1); }
    66%, 94% { opacity: 1; transform: none; } 100% { opacity: 0; }
  }

  /* ---- timers: timers that follow you (the ring drains 10–70 %, the time steps with it) ---- */
  .trk.sm, .lvl.sm { stroke-width: 4; }
  .tm-ring { stroke-dashoffset: 50; animation: timers-lv var(--T) linear infinite both; }
  @keyframes timers-lv { 0%, 10% { stroke-dashoffset: 0; } 70%, 94% { stroke-dashoffset: 100; } 100% { stroke-dashoffset: 0; } }
  .tm-n { fill: var(--text); font-size: 12px; font-weight: 650; font-variant-numeric: tabular-nums; opacity: 0; animation-duration: var(--T); animation-iteration-count: infinite; animation-fill-mode: both; }
  .tm-n.sm { font-size: 8.5px; }
  .tm-n.n2 { opacity: 1; }
  .tm-n.n0 { animation-name: timers-n0; } .tm-n.n1 { animation-name: timers-n1; } .tm-n.n2 { animation-name: timers-n2; } .tm-n.n3 { animation-name: timers-n3; }
  @keyframes timers-n0 { 0%, 24.9% { opacity: 1; } 25%, 100% { opacity: 0; } }
  @keyframes timers-n1 { 0%, 24.9% { opacity: 0; } 25%, 39.9% { opacity: 1; } 40%, 100% { opacity: 0; } }
  @keyframes timers-n2 { 0%, 39.9% { opacity: 0; } 40%, 54.9% { opacity: 1; } 55%, 100% { opacity: 0; } }
  @keyframes timers-n3 { 0%, 54.9% { opacity: 0; } 55%, 69.9% { opacity: 1; } 70%, 100% { opacity: 0; } }
  .timers-done { opacity: 0; animation: timers-done var(--T) infinite both; }
  @keyframes timers-done { 0%, 70% { opacity: 0; transform: scale(.3); animation-timing-function: cubic-bezier(.34, 1.56, .64, 1); } 76%, 94% { opacity: 1; transform: none; } 100% { opacity: 0; } }
  .timers-st, .timers-dn { opacity: 0; }
  .timers-st { animation: timers-st var(--T) infinite both; }
  @keyframes timers-st { 0%, 9.9% { opacity: 1; } 10%, 100% { opacity: 0; } }
  .timers-pa { animation: timers-pa var(--T) infinite both; }
  @keyframes timers-pa { 0%, 9.9% { opacity: 0; } 10%, 69.9% { opacity: 1; } 70%, 100% { opacity: 0; } }
  .timers-dn { animation: timers-dn var(--T) infinite both; }
  @keyframes timers-dn { 0%, 69.9% { opacity: 0; } 70%, 94% { opacity: 1; } 100% { opacity: 0; } }
  .timers-tap { animation: timers-tap var(--T) var(--out) infinite both; }
  @keyframes timers-tap { 0%, 6% { opacity: 0; transform: scale(1); } 8% { opacity: .9; } 20%, 100% { opacity: 0; transform: scale(2.4); } }
  .timers-cur { opacity: 0; animation: timers-cur var(--T) var(--io) infinite both; }
  @keyframes timers-cur {
    0% { transform: translate(176px, 140px); opacity: 0; } 2% { opacity: 1; } 6% { transform: translate(146px, 112px); }
    7% { transform: translate(146px, 112px) scale(.85); } 9% { transform: translate(146px, 112px); opacity: 1; }
    18%, 100% { transform: translate(178px, 134px); opacity: 0; }
  }
  .timers-pulse { fill: var(--live); filter: drop-shadow(0 0 3px var(--live)); opacity: 0; animation: timers-pulse var(--T) var(--io) infinite both; }
  @keyframes timers-pulse {
    0%, 9% { transform: translate(204px, 92px); opacity: 0; } 11% { transform: translate(204px, 92px); opacity: 1; }
    19% { transform: translate(256px, 92px); opacity: 1; } 22%, 100% { transform: translate(256px, 92px) scale(3); opacity: 0; }
  }
  .timers-ph { animation: timers-ph var(--T) linear infinite both; }
  @keyframes timers-ph {
    0%, 70% { transform: none; } 72%, 76%, 80% { transform: rotate(-5deg); } 74%, 78% { transform: rotate(5deg); } 82%, 100% { transform: none; }
  }
  .timers-rips { opacity: 0; animation: timers-rips var(--T) infinite both; }
  @keyframes timers-rips { 0%, 70% { opacity: 0; } 72%, 88% { opacity: 1; } 94%, 100% { opacity: 0; } }

  /* ---- meetings: never late for a meeting ---- */
  .meetings-ev { fill: color-mix(in srgb, var(--live) 26%, var(--surface)); stroke: var(--live); stroke-width: 1; }
  .meetings-evt { fill: var(--text); font-size: 6.5px; font-weight: 600; }
  .meetings-evs { fill: var(--muted); font-size: 6px; }
  .meetings-fly { opacity: 0; animation: meetings-fly var(--T) infinite both; }
  @keyframes meetings-fly {
    0%, 4% { opacity: 0; transform: none; } 7% { opacity: 1; transform: scale(1.08); animation-timing-function: cubic-bezier(.3, 0, .7, .4); }
    14% { transform: translate(-120px, -44px) scale(.9); animation-timing-function: cubic-bezier(.3, .6, .4, 1); }
    20% { opacity: 1; transform: translate(-247px, -34px) scale(.6); } 23%, 100% { opacity: 0; transform: translate(-247px, -34px) scale(.4); }
  }
  .meetings-isl { transform-origin: 50% 0; animation: meetings-isl var(--T) infinite both; }
  @keyframes meetings-isl {
    0%, 18% { transform: scale(.36, .12); opacity: 0; animation-timing-function: cubic-bezier(.34, 1.56, .64, 1); }
    20% { opacity: 1; } 30%, 62% { transform: none; opacity: 1; animation-timing-function: cubic-bezier(.65, 0, .35, 1); }
    70%, 100% { transform: scale(.36, .12); opacity: 0; }
  }
  .meetings-join { animation: meetings-join var(--T) infinite both; }
  @keyframes meetings-join { 0%, 32% { transform: none; } 36% { transform: scale(1.12); } 40% { transform: none; } 44% { transform: scale(1.12); } 48%, 100% { transform: none; } }
  .meetings-tap { animation: meetings-tap var(--T) var(--out) infinite both; }
  @keyframes meetings-tap { 0%, 53% { opacity: 0; transform: scale(1); } 55% { opacity: .9; } 67%, 100% { opacity: 0; transform: scale(2.2); } }
  .meetings-cur { opacity: 0; animation: meetings-cur var(--T) var(--io) infinite both; }
  @keyframes meetings-cur {
    0%, 40% { transform: translate(210px, 150px); opacity: 0; } 43% { opacity: 1; } 53% { transform: translate(202px, 61px); }
    55% { transform: translate(202px, 61px) scale(.85); } 58% { transform: translate(202px, 61px); opacity: 1; }
    68%, 100% { transform: translate(228px, 120px); opacity: 0; }
  }
  .meetings-call { opacity: 0; animation: meetings-call var(--T) infinite both; }
  @keyframes meetings-call {
    0%, 62% { opacity: 0; transform: scale(.85); animation-timing-function: cubic-bezier(.34, 1.56, .64, 1); }
    72%, 94% { opacity: 1; transform: none; } 100% { opacity: 0; }
  }

  /* ---- triggers: it knows the moment ---- */
  .triggers-fence { fill: color-mix(in srgb, var(--live) 10%, transparent); stroke: color-mix(in srgb, var(--live) 45%, transparent); stroke-width: 1.2; stroke-dasharray: 3 3; }
  .triggers-flash { fill: none; stroke: var(--live); stroke-width: 2; opacity: 0; animation: triggers-flash var(--T) var(--out) infinite both; }
  @keyframes triggers-flash { 0%, 32% { opacity: 0; transform: scale(1); } 34% { opacity: .9; } 46%, 100% { opacity: 0; transform: scale(1.25); } }
  .triggers-ph { transform: translateX(64px); animation: triggers-ph var(--T) var(--io) infinite both; }
  @keyframes triggers-ph {
    0%, 6% { transform: none; opacity: 0; } 9% { transform: none; opacity: 1; }
    34%, 94% { transform: translateX(64px); opacity: 1; } 100% { transform: translateX(64px); opacity: 0; }
  }
  .triggers-chip { animation: triggers-chip var(--T) infinite both; }
  @keyframes triggers-chip { 0%, 33% { transform: none; } 37% { transform: scale(1.08); } 41%, 100% { transform: none; } }
  .triggers-lit { animation: triggers-lit var(--T) infinite both; }
  @keyframes triggers-lit { 0%, 33% { opacity: 0; } 36%, 94% { opacity: 1; } 100% { opacity: 0; } }
  .triggers-pulse { fill: var(--live); filter: drop-shadow(0 0 3px var(--live)); opacity: 0; animation: triggers-pulse var(--T) var(--io) infinite both; }
  @keyframes triggers-pulse {
    0%, 36% { transform: translate(188px, 104px); opacity: 0; } 38% { transform: translate(188px, 104px); opacity: 1; }
    46% { transform: translate(222px, 104px); opacity: 1; } 49%, 100% { transform: translate(222px, 104px) scale(3); opacity: 0; }
  }
  .triggers-dim { fill: #000; opacity: .45; animation: triggers-dim var(--T) infinite both; }
  @keyframes triggers-dim { 0%, 47% { opacity: 0; } 52%, 94% { opacity: .45; } 100% { opacity: 0; } }
  .triggers-lock { animation: triggers-lock var(--T) infinite both; }
  @keyframes triggers-lock {
    0%, 48% { opacity: 0; transform: scale(.4); animation-timing-function: cubic-bezier(.34, 1.56, .64, 1); }
    53% { opacity: 1; transform: none; } 57% { transform: scale(1.1); } 60%, 94% { opacity: 1; transform: none; } 100% { opacity: 0; }
  }
  .triggers-shk { animation: triggers-shk var(--T) infinite both; }
  @keyframes triggers-shk { 0%, 54% { transform: translateY(-3.5px); animation-timing-function: cubic-bezier(.5, 0, .9, .5); } 57%, 100% { transform: none; } }
  .triggers-on { animation-duration: var(--T); animation-iteration-count: infinite; animation-fill-mode: both; }
  .triggers-on.k0 { animation-name: triggers-k0; } .triggers-on.k1 { animation-name: triggers-k1; } .triggers-on.k2 { animation-name: triggers-k2; }
  @keyframes triggers-k0 { 0%, 62% { opacity: 0; transform: scale(.92); animation-timing-function: cubic-bezier(.34, 1.56, .64, 1); } 66%, 94% { opacity: 1; transform: none; } 100% { opacity: 0; } }
  @keyframes triggers-k1 { 0%, 70% { opacity: 0; transform: scale(.92); animation-timing-function: cubic-bezier(.34, 1.56, .64, 1); } 74%, 94% { opacity: 1; transform: none; } 100% { opacity: 0; } }
  @keyframes triggers-k2 { 0%, 78% { opacity: 0; transform: scale(.92); animation-timing-function: cubic-bezier(.34, 1.56, .64, 1); } 82%, 94% { opacity: 1; transform: none; } 100% { opacity: 0; } }

  /* ---- clips: every clip, every code (the list shifts down one row when the code joins it) ---- */
  .clips-r { animation-duration: var(--T); animation-iteration-count: infinite; animation-fill-mode: both; }
  .clips-r.r0 { animation-name: clips-r0; } .clips-r.r1 { animation-name: clips-r1; } .clips-r.r2 { animation-name: clips-r2; } .clips-r.r3 { animation-name: clips-r3; }
  @keyframes clips-r0 { 0%, 2% { opacity: 0; transform: translateY(-8px); animation-timing-function: cubic-bezier(.2, .8, .2, 1); } 8%, 94% { opacity: 1; transform: none; } 100% { opacity: 0; } }
  @keyframes clips-r1 { 0%, 7% { opacity: 0; transform: translateY(-8px); animation-timing-function: cubic-bezier(.2, .8, .2, 1); } 13%, 94% { opacity: 1; transform: none; } 100% { opacity: 0; } }
  @keyframes clips-r2 { 0%, 12% { opacity: 0; transform: translateY(-8px); animation-timing-function: cubic-bezier(.2, .8, .2, 1); } 18%, 94% { opacity: 1; transform: none; } 100% { opacity: 0; } }
  @keyframes clips-r3 { 0%, 17% { opacity: 0; transform: translateY(-8px); animation-timing-function: cubic-bezier(.2, .8, .2, 1); } 23%, 94% { opacity: 1; transform: none; } 100% { opacity: 0; } }
  .clips-list { transform: translateY(34px); animation: clips-list var(--T) var(--io) infinite both; }
  @keyframes clips-list { 0%, 64% { transform: none; } 72%, 100% { transform: translateY(34px); } }
  .clips-new { animation: clips-new var(--T) infinite both; }
  @keyframes clips-new {
    0%, 68% { opacity: 0; transform: scale(.9); animation-timing-function: cubic-bezier(.34, 1.56, .64, 1); }
    74%, 94% { opacity: 1; transform: none; } 100% { opacity: 0; }
  }
  .clips-isl { transform-origin: 50% 0; animation: clips-isl var(--T) infinite both; }
  @keyframes clips-isl {
    0%, 28% { transform: scale(.4, .15); opacity: 0; animation-timing-function: cubic-bezier(.34, 1.56, .64, 1); }
    30% { opacity: 1; } 38%, 94% { transform: none; opacity: 1; } 100% { opacity: 0; }
  }
  .clips-btn { animation: clips-btn var(--T) infinite both; }
  @keyframes clips-btn { 0%, 53% { transform: none; } 55% { transform: scale(.9); } 58%, 100% { transform: none; } }
  .clips-cp { opacity: 0; animation: clips-cp var(--T) infinite both; }
  @keyframes clips-cp { 0%, 55.9% { opacity: 1; } 56%, 100% { opacity: 0; } }
  .clips-cd { animation: clips-cd var(--T) infinite both; }
  @keyframes clips-cd { 0%, 55.9% { opacity: 0; } 56%, 94% { opacity: 1; } 100% { opacity: 0; } }
  .clips-tap { animation: clips-tap var(--T) var(--out) infinite both; }
  @keyframes clips-tap { 0%, 53% { opacity: 0; transform: scale(1); } 55% { opacity: .9; } 66%, 100% { opacity: 0; transform: scale(2.2); } }
  .clips-cur { opacity: 0; animation: clips-cur var(--T) var(--io) infinite both; }
  @keyframes clips-cur {
    0%, 40% { transform: translate(300px, 150px); opacity: 0; } 43% { opacity: 1; } 52% { transform: translate(326px, 69px); }
    54% { transform: translate(326px, 69px) scale(.85); } 57% { transform: translate(326px, 69px); opacity: 1; }
    66%, 100% { transform: translate(320px, 130px); opacity: 0; }
  }
  .clips-fly { opacity: 0; animation: clips-fly var(--T) infinite both; }
  @keyframes clips-fly {
    0%, 57% { opacity: 0; transform: none; } 59% { opacity: 1; transform: scale(1.08); animation-timing-function: cubic-bezier(.3, 0, .7, .4); }
    64% { transform: translate(-100px, -30px) scale(1.04); animation-timing-function: cubic-bezier(.3, .6, .4, 1); }
    70% { opacity: 1; transform: translate(-200px, 2px); } 73%, 100% { opacity: 0; transform: translate(-200px, 2px) scale(.8); }
  }

  /* ---- dev: built for developers (a dark terminal in both themes) ---- */
  .term { fill: #0b0b0e; stroke: color-mix(in srgb, var(--line) 70%, #000); stroke-width: 1.2; filter: drop-shadow(0 8px 14px rgb(0 0 0 / .3)); }
  .term-bar { fill: #1c1c22; }
  .term-ti { fill: #a1a1aa; font-size: 7.5px; font-weight: 500; }
  .term-tx { fill: #e4e4e7; font-size: 9px; }
  .term-pr { fill: #34d399; }
  .term-l { fill: #3f3f46; } .term-l.g { fill: #34d399; opacity: .8; } .term-l.w { fill: #71717a; }
  .term-ok { fill: #34d399; font-size: 9px; font-weight: 700; }
  .dev-type { fill: #0b0b0e; transform-origin: 100% 50%; transform: scaleX(0); animation: dev-type var(--T) steps(13, end) infinite both; }
  @keyframes dev-type { 0%, 1% { transform: scaleX(1); } 8%, 100% { transform: scaleX(0); } }
  .dev-cover { fill: #0b0b0e; transform-origin: 50% 100%; transform: scaleY(0); animation: dev-cover var(--T) steps(7, end) infinite both; }
  @keyframes dev-cover { 0%, 9% { transform: scaleY(1); } 50%, 100% { transform: scaleY(0); } }
  .dev-lines { animation: dev-lines var(--T) infinite both; }
  @keyframes dev-lines { 0%, 94% { opacity: 1; } 100% { opacity: 0; } }
  .dev-ok { animation: dev-ok var(--T) infinite both; }
  @keyframes dev-ok { 0%, 50% { opacity: 0; transform: translateX(-4px); } 54%, 94% { opacity: 1; transform: none; } 100% { opacity: 0; } }
  .dev-pulse { fill: var(--live); filter: drop-shadow(0 0 3px var(--live)); opacity: 0; animation: dev-pulse var(--T) var(--io) infinite both; }
  @keyframes dev-pulse {
    0%, 54% { transform: translate(234px, 110px); opacity: 0; } 56% { transform: translate(234px, 110px); opacity: 1; }
    63% { transform: translate(268px, 110px); opacity: 1; } 66%, 100% { transform: translate(268px, 110px) scale(3); opacity: 0; }
  }
  .dev-clock { fill: var(--muted); font-size: 13px; font-weight: 600; }
  .dev-nt { fill: var(--text); font-size: 7.5px; font-weight: 650; }
  .dev-note { animation: dev-note var(--T) infinite both; }
  @keyframes dev-note {
    0%, 62% { opacity: 0; transform: translateY(-10px) scale(.9); animation-timing-function: cubic-bezier(.34, 1.56, .64, 1); }
    70%, 94% { opacity: 1; transform: none; } 100% { opacity: 0; }
  }
  .dev-ph { animation: dev-ph var(--T) linear infinite both; }
  @keyframes dev-ph {
    0%, 64% { transform: none; } 66%, 70%, 74% { transform: rotate(-5deg); } 68%, 72% { transform: rotate(5deg); } 76%, 100% { transform: none; }
  }
  .dev-rips { opacity: 0; animation: dev-rips var(--T) infinite both; }
  @keyframes dev-rips { 0%, 64% { opacity: 0; } 68%, 86% { opacity: 1; } 92%, 100% { opacity: 0; } }
  .dev-chip { animation: dev-chip var(--T) infinite both; }
  @keyframes dev-chip {
    0%, 76% { opacity: 0; transform: translateY(6px) scale(.9); animation-timing-function: cubic-bezier(.34, 1.56, .64, 1); }
    84%, 94% { opacity: 1; transform: none; } 100% { opacity: 0; }
  }

  /* ---- audio: your phone, the PC's mic (first the mic flows in, then the PC's sound flows out) ---- */
  .audio-a { animation: audio-a var(--T) infinite both; }
  @keyframes audio-a { 0%, 2% { opacity: 0; } 8%, 46% { opacity: 1; } 52%, 100% { opacity: 0; } }
  .audio-b { animation: audio-b var(--T) infinite both; }
  @keyframes audio-b { 0%, 48% { opacity: 0; } 54%, 94% { opacity: 1; } 100% { opacity: 0; } }
  .audio-pk { fill: var(--live); filter: drop-shadow(0 0 2px var(--live)); transform: translate(104px, 96px); animation: audio-pa .9s linear infinite; }
  .audio-pk.b { transform: translate(281px, 96px); animation-name: audio-pb; }
  .audio-pk.k1 { animation-delay: -.3s; } .audio-pk.k2 { animation-delay: -.6s; }
  @keyframes audio-pa { from { transform: translate(84px, 96px); opacity: 0; } 15%, 85% { opacity: 1; } to { transform: translate(124px, 96px); opacity: 0; } }
  @keyframes audio-pb { from { transform: translate(268px, 96px); opacity: 0; } 15%, 85% { opacity: 1; } to { transform: translate(294px, 96px); opacity: 0; } }
  .audio-hl { fill: none; stroke: var(--live); stroke-width: 1.5; }

  /* ---- camera: phone camera & screenshots ---- */
  .cam-sky { fill: color-mix(in srgb, #60a5fa 32%, var(--surface)); }
  .cam-sun { fill: var(--warn); }
  .cam-mt { fill: color-mix(in srgb, var(--live) 50%, var(--raised)); }
  .cam-hill { fill: color-mix(in srgb, var(--live) 75%, #000); }
  .cam-sh { fill: none; stroke: var(--text); stroke-width: 1.4; }
  .cam-shi { fill: var(--text); }
  .cam-live { fill: var(--danger); }
  .cam-lt { fill: #fff; font-size: 5.5px; font-weight: 700; letter-spacing: .04em; }
  .cam-tt { fill: var(--text); font-size: 7px; font-weight: 600; }
  .cam-ts { fill: var(--muted); font-size: 6.5px; }
  .camera-pan { animation: camera-pan var(--T) ease-in-out infinite both; }
  @keyframes camera-pan { 0%, 100% { transform: none; } 50% { transform: translateX(-8px); } }
  .camera-dot { fill: #fff; animation: camera-dot 1s steps(2, jump-none) infinite alternate; }
  @keyframes camera-dot { from { opacity: 1; } to { opacity: .2; } }
  .camera-win { animation: camera-win var(--T) infinite both; }
  @keyframes camera-win {
    0%, 2% { opacity: 0; transform: scale(.86); animation-timing-function: cubic-bezier(.34, 1.56, .64, 1); }
    12%, 94% { opacity: 1; transform: none; } 100% { opacity: 0; }
  }
  .camera-tap { animation: camera-tap var(--T) var(--out) infinite both; }
  @keyframes camera-tap { 0%, 48% { opacity: 0; transform: scale(1); } 50% { opacity: .9; } 62%, 100% { opacity: 0; transform: scale(2.4); } }
  .camera-flash { fill: #fff; opacity: 0; animation: camera-flash var(--T) infinite both; }
  @keyframes camera-flash { 0%, 50% { opacity: 0; } 52% { opacity: .85; } 60%, 100% { opacity: 0; } }
  .camera-thumb { opacity: 0; animation: camera-thumb var(--T) infinite both; }
  @keyframes camera-thumb {
    0%, 52% { opacity: 0; transform: none; } 54% { opacity: 1; transform: scale(1.06); animation-timing-function: cubic-bezier(.3, 0, .7, .4); }
    62% { transform: translate(108px, -34px) scale(.8); animation-timing-function: cubic-bezier(.3, .6, .4, 1); }
    70% { opacity: 1; transform: translate(215px, 34px) scale(.5); } 73%, 100% { opacity: 0; transform: translate(215px, 34px) scale(.5); }
  }
  .camera-toast { animation: camera-toast var(--T) infinite both; }
  @keyframes camera-toast {
    0%, 68% { opacity: 0; transform: translateY(8px) scale(.9); animation-timing-function: cubic-bezier(.34, 1.56, .64, 1); }
    76%, 94% { opacity: 1; transform: none; } 100% { opacity: 0; }
  }

  /* ---- home: works with Home Assistant ---- */
  .home-t { animation-duration: var(--T); animation-iteration-count: infinite; animation-fill-mode: both; }
  .home-t.t0 { animation-name: home-t0; } .home-t.t1 { animation-name: home-t1; } .home-t.t2 { animation-name: home-t2; }
  @keyframes home-t0 { 0%, 1% { opacity: 0; transform: scale(.85); animation-timing-function: cubic-bezier(.34, 1.56, .64, 1); } 8%, 94% { opacity: 1; transform: none; } 100% { opacity: 0; } }
  @keyframes home-t1 { 0%, 4% { opacity: 0; transform: scale(.85); animation-timing-function: cubic-bezier(.34, 1.56, .64, 1); } 11%, 94% { opacity: 1; transform: none; } 100% { opacity: 0; } }
  @keyframes home-t2 { 0%, 7% { opacity: 0; transform: scale(.85); animation-timing-function: cubic-bezier(.34, 1.56, .64, 1); } 14%, 94% { opacity: 1; transform: none; } 100% { opacity: 0; } }
  .home-pk, .home-back { fill: var(--live); filter: drop-shadow(0 0 3px var(--live)); opacity: 0; animation-duration: var(--T); animation-timing-function: var(--io); animation-iteration-count: infinite; animation-fill-mode: both; }
  .home-pk.p0 { animation-name: home-p0; } .home-pk.p1 { animation-name: home-p1; } .home-pk.p2 { animation-name: home-p2; }
  .home-back { animation-name: home-back; }
  @keyframes home-p0 {
    0%, 14% { transform: translate(126px, 62px); opacity: 0; } 16% { transform: translate(126px, 62px); opacity: 1; }
    23% { transform: translate(168px, 104px); opacity: 1; } 26%, 100% { transform: translate(168px, 104px) scale(2.5); opacity: 0; }
  }
  @keyframes home-p1 {
    0%, 18% { transform: translate(126px, 112px); opacity: 0; } 20% { transform: translate(126px, 112px); opacity: 1; }
    27% { transform: translate(168px, 108px); opacity: 1; } 30%, 100% { transform: translate(168px, 108px) scale(2.5); opacity: 0; }
  }
  @keyframes home-p2 {
    0%, 22% { transform: translate(126px, 162px); opacity: 0; } 24% { transform: translate(126px, 162px); opacity: 1; }
    31% { transform: translate(168px, 112px); opacity: 1; } 34%, 100% { transform: translate(168px, 112px) scale(2.5); opacity: 0; }
  }
  @keyframes home-back {
    0%, 68% { transform: translate(168px, 104px); opacity: 0; } 70% { transform: translate(168px, 104px); opacity: 1; }
    77% { transform: translate(126px, 62px); opacity: 1; } 80%, 100% { transform: translate(126px, 62px) scale(2.5); opacity: 0; }
  }
  .home-hub { animation: home-hub var(--T) infinite both; }
  @keyframes home-hub { 0%, 29% { transform: none; } 33% { transform: scale(1.1); } 38%, 100% { transform: none; } }
  .home-glow { fill: none; stroke: var(--live); stroke-width: 2; opacity: 0; animation: home-glow var(--T) var(--out) infinite both; }
  @keyframes home-glow { 0%, 30% { opacity: 0; transform: scale(1); } 32% { opacity: .9; } 46%, 100% { opacity: 0; transform: scale(1.45); } }
  .home-e { animation-duration: var(--T); animation-iteration-count: infinite; animation-fill-mode: both; }
  .home-e.e0 { animation-name: home-e0; } .home-e.e1 { animation-name: home-e1; } .home-e.e2 { animation-name: home-e2; } .home-e.e3 { animation-name: home-e3; }
  @keyframes home-e0 { 0%, 36% { opacity: 0; transform: translateX(-6px); animation-timing-function: cubic-bezier(.2, .8, .2, 1); } 42%, 94% { opacity: 1; transform: none; } 100% { opacity: 0; } }
  @keyframes home-e1 { 0%, 41% { opacity: 0; transform: translateX(-6px); animation-timing-function: cubic-bezier(.2, .8, .2, 1); } 47%, 94% { opacity: 1; transform: none; } 100% { opacity: 0; } }
  @keyframes home-e2 { 0%, 46% { opacity: 0; transform: translateX(-6px); animation-timing-function: cubic-bezier(.2, .8, .2, 1); } 52%, 94% { opacity: 1; transform: none; } 100% { opacity: 0; } }
  @keyframes home-e3 { 0%, 51% { opacity: 0; transform: translateX(-6px); animation-timing-function: cubic-bezier(.2, .8, .2, 1); } 57%, 94% { opacity: 1; transform: none; } 100% { opacity: 0; } }
  .home-et { fill: var(--text); font-size: 6.8px; }
  .home-on { animation: home-on var(--T) var(--io) infinite both; }
  @keyframes home-on { 0%, 64% { opacity: 0; } 68%, 100% { opacity: 1; } }
  .home-kn { fill: var(--surface); stroke: var(--line); stroke-width: .8; animation: home-kn var(--T) var(--io) infinite both; }
  @keyframes home-kn { 0%, 64% { transform: translateX(-6.5px); } 68%, 100% { transform: none; } }
  .home-s0 { opacity: 0; animation: home-s0 var(--T) infinite both; }
  @keyframes home-s0 { 0%, 77.9% { opacity: 1; } 78%, 100% { opacity: 0; } }
  .home-s1 { animation: home-s1 var(--T) infinite both; }
  @keyframes home-s1 { 0%, 77.9% { opacity: 0; } 78%, 100% { opacity: 1; } }

  /* ---- last: the feature wall (HTML chips: pop in once, staggered over ~40 % of a loop, then breathe) ---- */
  .wallart { display: grid; align-content: center; container-type: inline-size; }
  .wall {
    position: relative; list-style: none; margin: 0; padding: 4px 2px; display: grid; gap: 4px 6px;
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
  /* wider than the flyout: 3 columns (on a 6-track grid so a last lone chip sits centred) */
  @container (min-width: 470px) {
    .wall { grid-template-columns: repeat(6, minmax(0, 1fr)); }
    .feat { grid-column: span 2; }
    .feat:last-child:nth-child(3n + 1) { grid-column: 3 / span 2; }
  }
  .feat {
    position: relative; display: flex; align-items: center; gap: 7px; min-width: 0; height: 22px; padding: 0 9px 0 2px;
    border-radius: 999px; border: 1px solid var(--line); background: color-mix(in srgb, var(--surface) 90%, transparent);
    color: var(--text); font-size: 11.5px; font-weight: 500; line-height: 1;
    animation: w-pop .5s cubic-bezier(.34, 1.56, .64, 1) both; animation-delay: calc(var(--k) * .11s);
  }
  .feat::after {
    content: ''; position: absolute; inset: -1px; border-radius: inherit; pointer-events: none; opacity: 0;
    border: 1px solid color-mix(in srgb, var(--live) 50%, transparent);
    animation: w-glow 3.2s ease-in-out infinite alternate; animation-delay: calc(var(--k) * -.41s);
  }
  .fi {
    flex: none; display: grid; place-items: center; width: 17px; height: 17px; border-radius: 50%; color: var(--live);
    background: color-mix(in srgb, var(--live) 16%, transparent);
    animation: w-breathe 2.8s ease-in-out infinite alternate; animation-delay: calc(var(--k) * -.37s);
  }
  .fl { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .fk {
    flex: none; margin-right: -5px; padding: 2px 5px; border: 1px solid var(--line); border-radius: 6px; background: var(--raised);
    color: var(--muted); font: 600 9.5px/1 var(--font);
  }
  @keyframes w-pop { from { opacity: 0; transform: translateY(8px) scale(.8); } }
  @keyframes w-breathe { from { transform: scale(.92); } to { transform: scale(1.08); } }
  @keyframes w-glow { to { opacity: .8; } }

  /* reduced motion: the key frame, nothing moves */
  .still *, .still :global(*) { animation: none !important; }
  .still .feat::after { animation: none; }
  .still .s0-tap, .still .s0-cur, .still .s1-clip, .still .s3-cur, .still .s4-cur, .still .s4-call, .still .tap { opacity: 0; }
  .still .rip { opacity: .35; transform: scale(1.3); }
  .still .rip.r2 { opacity: .15; transform: scale(1.7); }
  .still .rip.r3 { display: none; }
  .still .s0-no { opacity: 0; }
  .still .s4-bar { opacity: 0; }
  .still .s5-cover { transform: scaleX(0); }
</style>
