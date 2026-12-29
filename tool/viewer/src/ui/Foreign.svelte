<script lang="ts">
  import type { Model } from '../lib/model';
  import { viewer } from '../lib/viewer.svelte';

  // Says that a file is not the repository's: the test that proves a finding, or its fix.
  let { file, from, to, M = viewer.M!, short = false }: { file: string; from?: number; to?: number; M?: Model; short?: boolean } = $props();
  const is = $derived(viewer.review?.foreign(file, M, from, to));
</script>

{#if is}<span class="shrink-0 rounded-full border border-dashed border-warn/70 px-2 font-sans text-[11px] leading-[18px] font-medium whitespace-nowrap text-warn" title={is === 'fix' ? "The proposed fix changed this. The repository doesn't have it" : "This file was added to prove the finding. The repository doesn't have it"}>{is === 'fix' ? 'proposed fix' : 'added for the proof'}{short ? '' : ', not in the repository'}</span>{/if}
