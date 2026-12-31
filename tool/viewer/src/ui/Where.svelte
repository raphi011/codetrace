<script lang="ts">
  import type { Snippet } from 'svelte';
  import { Library, Map } from '@lucide/svelte';
  import { shelf } from '../lib/shelf.svelte';
  import Themes from './Themes.svelte';

  // The first line of a page that isn't a recording: the way up, the same on each. A page that is a file has none.
  let { home = shelf.on ? shelf.home : '', map = shelf.map, tip = '', children }: { home?: string; map?: { name: string; href: string } | null; tip?: string; children?: Snippet } = $props();
  const link = 'flex min-w-0 items-center gap-1.5 text-mut hover:text-ink';
</script>

<div class="mb-5 flex items-start gap-4">
  <nav aria-label="Where" class="flex min-h-8 min-w-0 flex-1 flex-wrap items-center gap-x-5 gap-y-1 text-[13px]">
    {#if home}<a class={link} href={home}><Library size={14} class="shrink-0" aria-hidden="true" />Start page</a>{/if}
    {#if map}<a class={link} href={map.href} title={tip || undefined}><Map size={14} class="shrink-0" aria-hidden="true" /><span class="min-w-0 wrap-anywhere">Map of {map.name}</span></a>{/if}
    {@render children?.()}
  </nav>
  <Themes />
</div>
