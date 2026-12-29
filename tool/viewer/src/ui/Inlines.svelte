<script lang="ts">
  import { chat } from '../lib/chat.svelte';
  import { link, type At } from '../lib/context';
  import type { Inline } from '../lib/markdown';

  // Words of an answer. A place or a call that is in the trace leads there.
  let { of, at }: { of: Inline[]; at: At | null } = $props();
</script>

{#each of as x}{#if x.k === 'ref'}{const go = $derived(link(x.t, at))}{#if go}<button class="inline font-mono text-[0.92em] font-medium text-accent decoration-1 underline-offset-3 wrap-anywhere hover:underline" onclick={() => chat.visit(go)}>{x.t}</button>{:else}<span class="font-mono text-[0.92em]">{x.t}</span>{/if}{:else if x.k === 'code'}<code class="rounded bg-raised px-1 py-px font-mono text-[0.9em] wrap-anywhere">{x.t}</code>{:else if x.k === 'bold'}<strong class="font-semibold">{x.t}</strong>{:else if x.k === 'italic'}<em>{x.t}</em>{:else}{x.t}{/if}{/each}
