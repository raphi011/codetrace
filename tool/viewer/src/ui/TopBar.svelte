<script lang="ts">
  import { Check, ChevronDown, ChevronUp, Map, Minus, Search, TriangleAlert, X } from '@lucide/svelte';
  import { Tooltip } from 'bits-ui';
  import { shelf } from '../lib/shelf.svelte';
  import { viewer, type View } from '../lib/viewer.svelte';
  import { commit } from '../lib/words';
  import ChatButton from './ChatButton.svelte';
  import Options from './Options.svelte';
  import Packages from './Packages.svelte';
  import ShelfButton from './ShelfButton.svelte';

  const M = $derived(viewer.M), mac = /Mac|iP/.test(navigator.platform);
  const calls = $derived(M ? M.T.nodes.filter((_, i) => viewer.setup || !M.setup[i]).length : 0);
  const check = $derived(M?.T.said), git = $derived(M && commit(M));
  // Only what the reader has to know before trusting the page is in words. The rest is in the popup.
  const short = $derived(check && viewer.w >= 900 && (check.is === 'bad' || check.is === 'none') ? check.short : '');
  const views = $derived<{ id: View; name: string; go: () => void }[]>([
    ...(viewer.review ? [{ id: 'finding' as const, name: 'Finding', go: () => viewer.review!.go({ view: 'finding' }) }] : []),
    ...(M?.notes.story.length ? [{ id: 'story' as const, name: 'Story', go: () => viewer.toStory() }] : []),
    { id: 'read', name: 'Read', go: () => viewer.toRead() }, { id: 'calls', name: viewer.small ? 'Calls' : 'Call tree', go: () => viewer.toCalls() },
  ]);
  /** Where only a letter of the title would fit. It's in the popup then. */
  const cramped = $derived(viewer.small && (!!viewer.review || views.length > 2));
  const hits = $derived(viewer.hits.length > 0);
  const icon = 'grid size-7 shrink-0 place-items-center rounded text-mut hover:bg-raised hover:text-ink';
</script>

{#snippet matches()}
  <div class="flex h-8 min-w-0 items-center" role="group" aria-label="Matches">
    <button class="min-w-12 truncate font-mono text-xs {viewer.small ? 'flex-1' : 'max-w-36'}" title="Search again" onclick={() => (viewer.palette = true)}>{viewer.q}</button>
    <span class="shrink-0 px-2 text-xs whitespace-nowrap text-mut tabular-nums" aria-live="polite">{viewer.hit + 1} of {viewer.hits.length}</span>
    <button class={icon} title="Previous match (N)" aria-label="Previous match" onclick={() => viewer.nextHit(-1)}><ChevronUp size={15} /></button>
    <button class={icon} title="Next match (n)" aria-label="Next match" onclick={() => viewer.nextHit(1)}><ChevronDown size={15} /></button>
    <button class={icon} title="Forget this search" aria-label="Forget this search" onclick={() => viewer.clearHits()}><X size={14} /></button>
  </div>
{/snippet}

<header class="flex h-12 shrink-0 items-center gap-2 border-b bg-bg px-3 sm:gap-3 sm:px-4">
  {#if M && check}
    <div class="flex min-w-0 flex-1 items-center gap-3">
      {#if !cramped}<h1 class="min-w-0 truncate text-[15px] font-semibold tracking-tight" title={M.T.title}>{M.T.title}</h1>{/if}
      <Tooltip.Provider delayDuration={150}>
        <Tooltip.Root disableCloseOnTriggerClick>
          <Tooltip.Trigger class="flex h-7 shrink-0 items-center gap-1.5 rounded-md text-xs font-medium hover:bg-raised {short ? 'px-2' : 'w-7 justify-center'} {check.is === 'bad' ? 'bg-bad/10 text-bad' : check.is === 'vary' ? 'text-warn' : 'text-mut'}" aria-label="About this recording: {check.name}">
            {#if check.is === 'bad' || check.is === 'vary'}<TriangleAlert size={14} aria-hidden="true" />{:else if check.is !== 'good'}<Minus size={14} strokeWidth={2.5} aria-hidden="true" />{:else}<Check size={14} strokeWidth={2.5} aria-hidden="true" />{/if}{short}
          </Tooltip.Trigger>
          <Tooltip.Portal>
            <Tooltip.Content side="bottom" align="start" sideOffset={8} collisionPadding={8} class="pop z-50 max-w-md rounded-lg border bg-bg px-3.5 py-2.5 text-[13px] leading-relaxed shadow-pop">
              {#if cramped}<p class="mb-1.5 font-semibold wrap-anywhere">{M.T.title}</p>{/if}
              <p class="font-semibold {check.is === 'bad' ? 'text-bad' : check.is === 'vary' ? 'text-warn' : ''}">{check.name}</p><p class="text-mut">{check.tip}</p>
              {#if check.list.length}<ul class="mt-1 font-mono text-xs leading-5">{#each check.list as x}<li class="wrap-anywhere">{x}</li>{/each}</ul>{/if}
              {#each check.more as x}<p class="mt-1 text-mut wrap-anywhere">{x}</p>{/each}
              <div class="mt-2.5 border-t pt-2 text-mut">
                <p>{calls} {calls === 1 ? 'call' : 'calls'}</p>
                {#if git}<p class="wrap-anywhere">{git.text}</p>{#if git.dirty}<p class="text-warn">{git.dirty}</p>{/if}{/if}
              </div>
            </Tooltip.Content>
          </Tooltip.Portal>
        </Tooltip.Root>
      </Tooltip.Provider>
    </div>

    <div class="flex shrink-0 rounded-lg bg-raised p-0.5" role="group" aria-label="View">
      {#each views as v (v.id)}<button class="h-7 rounded-md px-2 text-[13px] font-medium transition-colors sm:px-3.5 {viewer.view === v.id ? 'bg-bg text-ink shadow-sm' : 'text-mut hover:text-ink'}" aria-pressed={viewer.view === v.id} onclick={v.go}>{v.name}</button>{/each}
    </div>

    <div class="flex items-center justify-end gap-1 {viewer.w >= 900 && !(hits && viewer.w < 1440) ? 'min-w-0 flex-1 sm:gap-1.5' : 'shrink-0 max-sm:gap-0'}">
      {#if hits && !viewer.small}<div class="rounded-md border bg-surface pl-2.5">{@render matches()}</div>{/if}
      {#if viewer.w >= (hits ? 1440 : 1100)}
        <button class="flex h-8 w-56 min-w-28 items-center gap-2 rounded-md border bg-surface px-2.5 text-[13px] text-mut hover:border-mut/50 hover:text-ink" onclick={() => (viewer.palette = true)}>
          <Search size={14} class="shrink-0" /><span class="min-w-0 flex-1 truncate">Find call or value</span><kbd class="shrink-0 rounded border bg-bg px-1.5 font-sans text-[11px] leading-4.5">{mac ? '⌘' : 'Ctrl'} K</kbd>
        </button>
      {:else}<button class="{icon} size-8!" title="Find call or value ({mac ? '⌘' : 'Ctrl'} K)" aria-label="Find call or value" onclick={() => (viewer.palette = true)}><Search size={16} /></button>{/if}
      <Packages compact={hits && viewer.w < 1300} />
      {#if shelf.map && viewer.w >= 560}<a class="{icon} size-8!" href={shelf.map.href} title="Map of {shelf.map.name}" aria-label="Map of {shelf.map.name}"><Map size={16} aria-hidden="true" /></a>{/if}
      <ShelfButton /><ChatButton />
      <Options />
    </div>
  {:else}
    <h1 class="flex-1 text-[15px] font-semibold">codetrace</h1>
  {/if}
</header>
{#if M && hits && viewer.small}<div class="shrink-0 border-b bg-surface py-1 pr-1.5 pl-3">{@render matches()}</div>{/if}
