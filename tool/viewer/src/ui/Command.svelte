<script lang="ts">
  import { Check, Copy } from '@lucide/svelte';

  // A command to run in a terminal, as the page can't run one.
  let { text }: { text: string } = $props();
  let copied = $state(false), timer: ReturnType<typeof setTimeout> | undefined;
  async function copy() { try { await navigator.clipboard.writeText(text); copied = true; clearTimeout(timer); timer = setTimeout(() => (copied = false), 1600); } catch { /* it can be selected */ } }
</script>

<span class="flex items-start gap-1 rounded-md bg-raised/70 py-1 pr-1 pl-2.5"><code class="min-w-0 flex-1 py-0.5 font-mono text-xs leading-relaxed wrap-anywhere select-all">{text}</code><button class="grid size-6 shrink-0 place-items-center rounded text-mut hover:bg-bg hover:text-ink" title="Copy" aria-label="Copy the command" onclick={copy}>{#if copied}<Check size={13} class="text-accent" aria-hidden="true" /><span class="sr-only" role="status">Copied</span>{:else}<Copy size={13} aria-hidden="true" />{/if}</button></span>
