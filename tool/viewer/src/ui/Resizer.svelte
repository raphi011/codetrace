<script lang="ts">
  import { viewer } from '../lib/viewer.svelte';

  // The edge between two panes: drag it, or use the arrow keys. The size is kept in this browser.
  let { name, size, min, max, edge, label }: { name: string; size: number; min: number; max: number; edge: 'left' | 'right' | 'bottom'; label: string } = $props();
  const flat = $derived(edge === 'bottom'), sign = $derived(edge === 'left' ? -1 : 1);
  let from: { at: number; size: number } | null = $state(null);
  const set = (px: number) => viewer.resize(name, Math.min(max, Math.max(min, px)));
</script>

<!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions -->
<div
  role="separator" tabindex="0" aria-label={label} aria-orientation={flat ? 'horizontal' : 'vertical'} aria-valuenow={size} aria-valuemin={min} aria-valuemax={max}
  class="absolute z-10 touch-none transition-colors hover:bg-accent/40 focus-visible:bg-accent/40 {from ? 'bg-accent/60' : ''} {flat ? 'inset-x-0 -bottom-0.5 h-1 cursor-row-resize' : 'inset-y-0 w-1 cursor-col-resize'} {edge === 'left' ? '-left-0.5' : edge === 'right' ? '-right-0.5' : ''}"
  onpointerdown={(e) => { from = { at: flat ? e.clientY : e.clientX, size }; e.currentTarget.setPointerCapture(e.pointerId); e.preventDefault(); }}
  onpointermove={(e) => { if (from) set(from.size + sign * ((flat ? e.clientY : e.clientX) - from.at)); }}
  onpointerup={() => (from = null)} onpointercancel={() => (from = null)}
  onkeydown={(e) => { const d = { ArrowRight: 16, ArrowLeft: -16, ArrowDown: 16, ArrowUp: -16 }[e.key]; if (d) { e.preventDefault(); set(size + sign * d); } }}
></div>
