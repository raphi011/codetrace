<script lang="ts">
  import ChevronRight from '@lucide/svelte/icons/chevron-right';
  import type { Tree } from '../lib/values';
  import Bits from './Bits.svelte';
  import ValueTree from './ValueTree.svelte';

  // A recorded value as a tree. What fits on a line stays on one.
  // The root has no line of its own, its name is above it.
  let { v, name = '', depth = 0, root = false }: { v: Tree; name?: string; depth?: number; root?: boolean } = $props();
  const PAGE = 20;
  const flat = $derived(v.kind === 'atom' || (v.t.length + name.length <= 42 && !v.more));
  let picked: boolean | null = $state(null), all = $state(false);
  const open = $derived(picked ?? depth < 3), items = $derived(v.kind === 'atom' ? [] : all ? v.items : v.items.slice(0, PAGE));
</script>

{#snippet key()}{#if /^\W/.test(name) || name.includes('{')}<Bits text={name} /><span class="t-mut">:</span>{:else}<span class="t-mut">{name}</span>{/if}{/snippet}

{#snippet body()}
  {#each items as x}<ValueTree v={x.v} name={x.k} depth={depth + 1} />{/each}
  {#if v.kind !== 'atom'}
    {#if v.items.length > items.length}<button class="ml-[18px] text-xs text-accent hover:underline" onclick={() => (all = true)}>Show {v.items.length - items.length} more</button>{/if}
    {#if v.more}<div class="pl-[18px] font-sans text-xs text-mut italic" title="The recording cuts large values and leaves out what isn't of your module">… not all of it was recorded</div>{/if}
  {/if}
{/snippet}

{#if flat && root}
  <div class="wrap-anywhere whitespace-pre-wrap"><Bits text={v.t} /></div>
{:else if root}
  {#if v.kind !== 'atom' && v.type}<div class="t-type wrap-anywhere">{v.type}</div>{/if}
  <div class="-ml-1">{@render body()}</div>
{:else if flat}
  <div class="py-px pl-[18px] -indent-3 wrap-anywhere whitespace-pre-wrap"><span class="ml-3">{#if name}{@render key()}{' '}{/if}<Bits text={v.t} /></span></div>
{:else if v.kind !== 'atom'}
  <div>
    <button class="flex w-full items-center gap-1 rounded py-px hover:bg-surface" aria-expanded={open} onclick={() => (picked = !open)}>
      <ChevronRight size={14} class="shrink-0 text-mut transition-transform duration-150 motion-reduce:transition-none {open ? 'rotate-90' : ''}" aria-hidden="true" />
      <span class="min-w-0 truncate">{#if name}{@render key()}{' '}{/if}{#if open}<span class="text-xs text-mut">{v.type}{v.kind !== 'struct' ? ` ${v.items.length}${v.more ? '+' : ''} ${v.items.length === 1 ? 'item' : 'items'}` : ''}</span>{:else}<Bits text={v.t.length > 160 ? v.t.slice(0, 160) + '…' : v.t} />{/if}</span>
    </button>
    {#if open}
      <div class="ml-[6.5px] border-l pl-2">{@render body()}</div>
    {/if}
  </div>
{/if}
