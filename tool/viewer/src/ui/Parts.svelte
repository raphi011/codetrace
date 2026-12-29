<script lang="ts">
  import type { Part } from '../lib/viewer.svelte';

  // A note's words. Recorded values lead to where they were recorded.
  let { parts }: { parts: Part[] } = $props();
</script>

{#each parts as p}{#if p.v !== undefined}<button class="inline rounded bg-accent/10 px-1 font-mono text-[0.9em] font-medium text-accent wrap-anywhere hover:bg-accent/20" title="Show where this was recorded" onclick={p.go}>{p.v}</button>{:else}<span>{p.t}</span>{/if}{/each}
