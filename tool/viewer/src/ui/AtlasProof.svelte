<script lang="ts">
  import { ArrowUpRight, Check, Copy } from '@lucide/svelte';
  import { atlas } from '../lib/atlas.svelte';
  import { plain } from '../lib/markdown';
  import { shelf } from '../lib/shelf.svelte';

  // Leads to a call in a recording: codetrace serve opens it. A page that is a file can't, so there it copies the command that prints the call.
  let { recording, call, old = false }: { recording: number; call: number; old?: boolean } = $props();
  const A = atlas!, r = $derived(A.D.recordings[recording]), does = $derived(A.command(recording, call)), name = $derived(plain(r.title)), what = $derived(call < 0 ? name : `call ${call} of ${name}`);
  const look = 'inline-flex max-w-full min-w-0 items-center gap-1 rounded text-[13px] text-accent hover:underline';
</script>

{#if shelf.on}<a class={look} href="call/{encodeURIComponent(r.name)}/{Math.max(0, call)}" title="Open {what}, recorded {r.date}{old ? ', before a change' : ''}"><span class="truncate">{what}</span><ArrowUpRight size={13} class="shrink-0" aria-hidden="true" /></a>
{:else}<button class={look} title="Copy the command that shows it: {does}" onclick={() => A.copy(does)}><span class="truncate">{what}</span>{#if A.copied === does}<Check size={13} class="shrink-0" aria-hidden="true" /><span class="sr-only" role="status">Copied</span>{:else}<Copy size={12} class="shrink-0" aria-hidden="true" />{/if}</button>{/if}{#if old}<span class="shrink-0 text-xs text-warn">before a change</span>{/if}
