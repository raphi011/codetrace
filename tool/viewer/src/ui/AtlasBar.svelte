<script lang="ts">
  import { atlas, STATES } from '../lib/atlas.svelte';

  // How many of some functions are in which state. The colours aren't all: what isn't known is striped, and the title says it in words.
  let { fns, class: more = 'h-1.5' }: { fns: number[]; class?: string } = $props();
  const n = $derived(atlas!.states(fns)), says = $derived(STATES.filter((s) => n[s.id]).map((s) => `${n[s.id]} ${s.name.toLowerCase()}`).join(', '));
</script>

<span class="flex gap-px overflow-hidden rounded-full {more}" role="img" aria-label={says} title={says}>
  {#each STATES as s (s.id)}{#if n[s.id]}<span class="state-{s.id} h-full min-w-[3px]" style:flex="{n[s.id]} 1 0"></span>{/if}{/each}
</span>
