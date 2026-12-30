<script lang="ts">
  import { onMount, tick } from 'svelte';
  import { VList, type VListHandle } from 'virtua/svelte';
  import { chat } from '../lib/chat.svelte';
  import { nav } from '../lib/history.svelte';
  import { viewer } from '../lib/viewer.svelte';
  import Toks from './Toks.svelte';

  // A whole source file, scrolled to one line.
  let { file, line }: { file: string; line: number } = $props();
  const lines = $derived(viewer.M!.code(file));
  // A wrapped line hangs below its own indent, so the shape of the code stays.
  const indent = (i: number) => /^\s*/.exec(viewer.M!.raw(file)[i])![0].replace(/\t/g, '  ').length;
  let list: VListHandle | undefined = $state();
  $effect(() => { const i = line - 1; void file; if (list) { const l = list; void tick().then(() => l.scrollToIndex(i, { align: 'center' })); } });
  onMount(() => nav.keep('source', { save: () => list?.getScrollOffset(), restore: (y: number) => list?.scrollTo(y) }));
</script>

<VList bind:this={list} data={lines} getKey={(_, i) => i} class="font-mono text-[13px] leading-[22px]">
  {#snippet children(toks, i)}
    <div data-file={file} data-line={i + 1} class="relative flex {chat.marked(file, i + 1, -1) ? 'bg-accent/20' : ''} {i + 1 === line ? 'bg-accent/12 before:absolute before:inset-y-0 before:left-0 before:w-[3px] before:bg-accent' : ''}">
      <span data-no title="Select this line. Drag, or hold shift and click another number, for more" class="w-12 shrink-0 cursor-pointer pr-3 text-right hover:text-ink text-xs leading-[22px] tabular-nums select-none {i + 1 === line ? 'font-medium text-ink' : 'text-mut'}">{i + 1}</span>
      <div class="min-h-[22px] min-w-0 flex-1 pr-3 whitespace-pre-wrap wrap-anywhere" style:padding-left="{indent(i) + 2}ch" style:text-indent="-2ch"><Toks {toks} strip /></div>
    </div>
  {/snippet}
</VList>
