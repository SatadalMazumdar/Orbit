<!-- SPDX-License-Identifier: GPL-3.0-or-later -->
<script lang="ts">
  // Slide to confirm (shut down): drag the knob to the end. Let go early and it springs back. Keyboard: hold
  // Enter or Space until it reaches the end. Undo still follows (the action goes out with a 10 s delay).
  import { Spring } from 'svelte/motion';
  import Icon from './Icon.svelte';
  import { reduced } from '../lib/ui.svelte';

  let { label, icon = 'power', onconfirm, disabled = false }: { label: string; icon?: string; onconfirm: () => void; disabled?: boolean } = $props();

  let track: HTMLElement;
  const x = new Spring(0, { stiffness: 0.18, damping: 0.55 });
  let dragging = $state(false), max = $state(1), start = 0, base = 0, keyT = 0, done = false;

  const KNOB = 44;
  function measure() { max = Math.max(1, track.clientWidth - KNOB - 8); }
  function down(e: PointerEvent) {
    if (disabled || e.button !== 0) return;
    measure();
    dragging = true;
    start = e.clientX;
    base = x.current;
    (e.currentTarget as HTMLElement).setPointerCapture(e.pointerId);
  }
  function move(e: PointerEvent) {
    if (!dragging) return;
    x.set(Math.max(0, Math.min(1, base + (e.clientX - start) / max)), { instant: true });
  }
  function up() {
    if (!dragging) return;
    dragging = false;
    finish(x.current >= 0.9);
  }
  function finish(ok: boolean) {
    if (ok && !done) {
      done = true;
      x.set(1, { instant: reduced() });
      onconfirm();
      setTimeout(() => { done = false; x.set(0, { instant: reduced() }); }, 900);
    } else x.set(0, { instant: reduced() });
  }
  function key(e: KeyboardEvent) {
    if (e.key !== 'Enter' && e.key !== ' ') return;
    e.preventDefault();
    if (e.type === 'keydown' && !e.repeat && !disabled) {
      const t0 = performance.now();
      const step = () => {
        const p = Math.min(1, (performance.now() - t0) / 800);
        x.set(p, { instant: true });
        if (p >= 1) { keyT = 0; finish(true); } else keyT = requestAnimationFrame(step);
      };
      keyT = requestAnimationFrame(step);
    } else if (e.type === 'keyup' && keyT) { cancelAnimationFrame(keyT); keyT = 0; finish(false); }
  }
</script>

<div class="slide" class:disabled bind:this={track} style:--x={x.current} style:--max={`${max}px`}>
  <span class="fill" aria-hidden="true"></span>
  <span class="lbl" aria-hidden="true">{label}<Icon name="chevron_right" size={14} /></span>
  <button type="button" class="knob" class:dragging {disabled} aria-label={`${label}: drag to the end, or hold Enter`}
    onpointerdown={down} onpointermove={move} onpointerup={up} onpointercancel={up} onkeydown={key} onkeyup={key}>
    <Icon name={icon} size={18} />
  </button>
</div>

<style>
  .slide {
    position: relative; height: 52px; border-radius: 26px; background: var(--raised); overflow: hidden; user-select: none;
    border: 1px solid color-mix(in srgb, var(--danger) 25%, var(--line));
  }
  .slide.disabled { opacity: .5; }
  .fill {
    position: absolute; inset: 0; border-radius: inherit; background: color-mix(in srgb, var(--danger) 22%, transparent);
    transform-origin: left; transform: scaleX(calc((var(--x) * var(--max) + 48px) / (var(--max) + 52px)));
  }
  .lbl {
    position: absolute; inset: 0; display: flex; align-items: center; justify-content: center; gap: 4px; padding-left: 40px;
    font-size: 13px; font-weight: 500; color: var(--muted); opacity: calc(1 - var(--x) * 1.6);
  }
  .knob {
    position: absolute; left: 4px; top: 3px; width: 44px; height: 44px; border-radius: 50%; display: grid; place-items: center;
    background: var(--danger); color: #fff; box-shadow: 0 4px 14px -4px color-mix(in srgb, var(--danger) 70%, #000);
    transform: translateX(calc(var(--x) * var(--max))); touch-action: none; cursor: grab;
  }
  .knob.dragging { cursor: grabbing; }
  .knob:disabled { cursor: default; }
</style>
