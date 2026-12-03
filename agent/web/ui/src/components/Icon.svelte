<!-- SPDX-License-Identifier: GPL-3.0-or-later -->
<script lang="ts">
  // A lucide glyph by name (constant markup from lib/icons.ts, never device data).
  import { I } from '../lib/icons';
  let { name, size = 18, stroke = 2 }: { name: string; size?: number; stroke?: number } = $props();
  const markup = $derived(Object.hasOwn(I, name) ? I[name] : I.other);
</script>

<svg class="icon" viewBox="0 0 24 24" width={size} height={size} fill="none" stroke="currentColor" stroke-width={stroke}
  stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">{@html markup}</svg>
