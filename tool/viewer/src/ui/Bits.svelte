<script lang="ts">
  import { bits } from '../lib/values';

  // A recorded value, coloured.
  let { text }: { text: string } = $props();
</script>

{#each bits(text) as b}<span class={b.c}>{b.t}</span>{/each}
