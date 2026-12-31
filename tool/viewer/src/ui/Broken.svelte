<script lang="ts">
  import { untrack } from 'svelte';
  import { viewer } from '../lib/viewer.svelte';

  // What is shown instead of a view that failed.
  let { e, again }: { e: unknown; again: () => void } = $props();
  // Going somewhere else tries again.
  const M = viewer.M, view = viewer.view;
  $effect(() => { if (viewer.M !== M || viewer.view !== view) untrack(again); });
  const button = 'h-9 rounded-md border px-3 font-medium hover:bg-surface';
</script>

<div role="alert" class="m-auto max-w-lg p-8">
  <h2 class="text-lg font-semibold">This view failed</h2>
  <p class="mt-1 font-mono text-[13px] text-mut wrap-anywhere">{e instanceof Error ? e.message : String(e)}</p>
  <div class="mt-4 flex gap-2">
    {#if viewer.review}<button class={button} onclick={() => viewer.review!.leave()}>All findings</button>{/if}
    {#if viewer.walk}<button class={button} onclick={() => viewer.walk!.leave()}>All changes</button>{/if}
    <button class={button} onclick={again}>Try again</button>
  </div>
</div>
