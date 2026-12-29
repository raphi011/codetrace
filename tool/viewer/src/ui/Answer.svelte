<script lang="ts">
  import type { At } from '../lib/context';
  import { blocks } from '../lib/markdown';
  import Inlines from './Inlines.svelte';

  // The Markdown of an answer. It becomes elements here, never HTML from the agent.
  let { text, at }: { text: string; at: At | null } = $props();
  const list = $derived(blocks(text));
</script>

<div class="space-y-2.5 text-[14px] leading-[1.6] wrap-anywhere">
  {#each list as b}
    {#if b.k === 'p'}<p><Inlines of={b.of} {at} /></p>
    {:else if b.k === 'h'}<h3 class="pt-1 font-semibold"><Inlines of={b.of} {at} /></h3>
    {:else if b.k === 'li'}<div class="flex gap-2 not-first:-mt-1" style:padding-left="{b.depth * 16}px"><span class="min-w-3 shrink-0 text-mut tabular-nums" aria-hidden="true">{b.mark}</span><p class="min-w-0 flex-1"><Inlines of={b.of} {at} /></p></div>
    {:else if b.k === 'pre'}<!-- svelte-ignore a11y_no_noninteractive_tabindex --><pre tabindex="0" class="overflow-x-auto rounded-md border bg-surface px-3 py-2 font-mono text-[12.5px] leading-normal">{b.t}</pre>
    {:else if b.k === 'quote'}<blockquote class="border-l-2 pl-3 text-mut"><Inlines of={b.of} {at} /></blockquote>
    {:else if b.k === 'hr'}<hr />
    {:else if b.k === 'table'}
      <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
      <div class="overflow-x-auto" tabindex="0" role="region" aria-label="Table"><table class="w-full border-collapse text-[13px] leading-normal"><thead><tr>{#each b.head as c}<th class="border-b py-1 pr-3 text-left align-bottom font-semibold"><Inlines of={c} {at} /></th>{/each}</tr></thead><tbody>{#each b.rows as r}<tr>{#each r as c}<td class="border-b py-1 pr-3 align-top"><Inlines of={c} {at} /></td>{/each}</tr>{/each}</tbody></table></div>
    {/if}
  {/each}
</div>
