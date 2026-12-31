<script lang="ts">
  import { ArrowLeft, ChevronLeft, ChevronRight, TriangleAlert } from '@lucide/svelte';
  import { path } from '../lib/path.svelte';
  import { viewer } from '../lib/viewer.svelte';

  // Which stop of a path this story is, and the way to the others.
  const s = path.stops[path.at], before = path.beside(-1), after = path.beside(1);
  const step = 'grid size-7 shrink-0 place-items-center rounded-md text-mut hover:bg-raised hover:text-ink aria-disabled:cursor-default aria-disabled:opacity-35 aria-disabled:hover:bg-transparent';
  const note = $derived(s.state === 'stale' ? (viewer.small ? 'Out of date' : 'The code has changed since this was recorded') : s.state === 'doubt' ? (viewer.small ? 'In doubt' : 'A later run doesn’t bear out this story') : s.state === 'look' ? (viewer.small ? 'In doubt' : 'This story can be about other calls than its author meant') : '');
  $effect(() => path.follow());
  function key(e: KeyboardEvent) {
    if ((e.key !== '[' && e.key !== ']') || e.defaultPrevented || viewer.palette || e.metaKey || e.ctrlKey || e.altKey || (e.target as Element | null)?.closest?.('input,select,textarea,[role=dialog]:not([data-enlarged]),[role=menu]')) return;
    const to = e.key === '[' ? before : after; if (to >= 0) location.href = path.href(to);
  }
</script>

<svelte:window onkeydown={key} onpageshow={() => path.load()} />

{#snippet icon(k: string)}{#if k === '['}<ChevronLeft size={16} aria-hidden="true" />{:else}<ChevronRight size={16} aria-hidden="true" />{/if}{/snippet}
{#snippet arrow(to: number, name: string, k: string)}
  {#if to < 0}<span class={step} role="link" aria-disabled="true" aria-label={name}>{@render icon(k)}</span>
  {:else}<a class={step} href={path.href(to)} title="{name}: {path.stops[to].title} ({k})" aria-label={name}>{@render icon(k)}</a>{/if}
{/snippet}

<nav aria-label="Path" class="flex h-10 shrink-0 items-center gap-2 border-b bg-surface px-2 text-[13px] sm:gap-3 sm:px-3">
  <a class="flex h-7 min-w-0 items-center gap-1.5 rounded-md px-2 font-medium hover:bg-raised {viewer.small ? 'shrink-0' : 'shrink'}" href={path.home} title="All stops of {path.data!.title}"><ArrowLeft size={15} class="shrink-0" aria-hidden="true" /><span class="truncate">{viewer.small ? 'Path' : path.data!.title}</span></a>
  <div class="flex shrink-0 items-center">
    {@render arrow(before, 'Previous stop', '[')}
    <span class="px-1 text-mut tabular-nums">{path.at + 1} of {path.stops.length}</span>
    {@render arrow(after, 'Next stop', ']')}
  </div>
  {#if note}<span class="flex min-w-0 shrink items-center gap-1.5 text-warn" title={(s.say ?? []).join('. ')}><TriangleAlert size={14} class="shrink-0" aria-hidden="true" /><span class="truncate">{note}</span></span>{/if}
  <span class="min-w-0 flex-1 truncate font-medium">{viewer.small && !note && !path.has(path.at) ? s.title : ''}</span>
  {#if path.has(path.at)}
    {#if after >= 0}<a class="flex h-7 min-w-0 items-center gap-1 rounded-md bg-accent pr-1.5 pl-2.5 font-medium text-accent-ink" href={path.href(after)}><span class="truncate">Next{viewer.small ? '' : ': ' + path.stops[after].title}</span><ChevronRight size={15} class="shrink-0" aria-hidden="true" /></a>
    {:else}<a class="flex h-7 shrink-0 items-center rounded-md bg-accent px-2.5 font-medium text-accent-ink" href={path.home}>End of the path</a>{/if}
  {/if}
</nav>
