<script lang="ts">
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
  import { viewer } from '../lib/viewer.svelte';
  import Parts from './Parts.svelte';

  // What happened, in a few sentences, and what may be wrong with it.
  const notes = $derived(viewer.M!.notes), risks = $derived(notes.list.filter((n) => n.kind === 'risk'));
</script>

<section aria-label="What happened" class="flex w-full flex-wrap gap-x-12 gap-y-5 border-b px-4 pt-5 pb-5 md:px-7 md:pt-7 md:pb-6">
  {#if notes.summary}<p class="max-w-[62ch] flex-[1_1_340px] text-[17px] leading-[1.6] text-pretty"><Parts parts={viewer.parts(notes.summary)} /></p>{/if}
  {#if risks.length}
    <div class="min-w-0 flex-[1_1_300px]">
      <h2 class="mb-1.5 flex items-center gap-1.5 text-[13px] font-semibold text-warn"><TriangleAlert size={14} />{risks.length} possible {risks.length === 1 ? 'problem' : 'problems'} to look at</h2>
      {#each risks as n (n)}
        <button class="-ml-2 flex w-full gap-2.5 rounded-md px-2 py-1.5 text-[13px] leading-normal transition-colors hover:bg-raised" onclick={() => viewer.go(n.call, n.line)}>
          <span class="mt-[7px] size-1.5 shrink-0 rounded-full bg-warn" aria-hidden="true"></span><span class="min-w-0 flex-1 text-pretty">{viewer.words(n)}</span>
        </button>
      {/each}
    </div>
  {/if}
</section>
