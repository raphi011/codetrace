<script lang="ts">
  import { Check, Copy } from '@lucide/svelte';
  import { atlas } from '../lib/atlas.svelte';

  // A command to run in a terminal, as the page can't run one.
  let { text }: { text: string } = $props();
</script>

<span class="flex items-start gap-1 rounded-md bg-raised/70 py-1 pr-1 pl-2.5"><code class="min-w-0 flex-1 py-0.5 font-mono text-xs leading-relaxed wrap-anywhere select-all">{text}</code><button class="grid size-6 shrink-0 place-items-center rounded text-mut hover:bg-bg hover:text-ink" title="Copy" aria-label="Copy the command" onclick={() => atlas!.copy(text)}>{#if atlas!.copied === text}<Check size={13} class="text-accent" />{:else}<Copy size={13} />{/if}</button></span>
