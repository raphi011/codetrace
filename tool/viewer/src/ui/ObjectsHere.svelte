<script lang="ts">
  import { named, objectsIn } from '../lib/objects';
  import { viewer } from '../lib/viewer.svelte';

  // The objects of a call, each with a way to its history.
  let { call }: { call: number } = $props();
  const FEW = 8, STEP = 50, list = $derived(objectsIn(viewer.M!, call));
  let most = $state(FEW);
  $effect(() => { void call; most = FEW; });
</script>

{#if list.length}
  <section class="border-b px-4 py-3.5 last:border-0">
    <h3 class="text-[13px] font-semibold text-mut">Follow an object</h3>
    <div class="mt-2 flex flex-wrap gap-1.5">
      {#each list.slice(0, most) as x (x.o.id)}
        <button class="max-w-full truncate rounded-md border px-2 py-1 font-mono text-xs hover:bg-surface pointer-coarse:py-2" title="What happened to {named(x.o)} in this run" onclick={() => viewer.show({ objects: true, object: x.o.id })}>{#if x.as.length}<span class="text-mut">{x.as.join(', ')}</span>{' '}{/if}{named(x.o)}</button>
      {/each}
      {#if list.length > most}<button class="px-2 py-1 text-xs font-medium text-mut hover:text-ink" title="Show {Math.min(STEP, list.length - most)} of them" onclick={() => (most += STEP)}>{list.length - most} more</button>{/if}
    </div>
  </section>
{/if}
