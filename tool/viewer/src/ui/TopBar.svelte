<script lang="ts">
  import { Check, ChevronDown, ChevronUp, FolderOpen, Search, TriangleAlert, X } from '@lucide/svelte';
  import { Tooltip } from 'bits-ui';
  import { viewer, type View } from '../lib/viewer.svelte';
  import Options from './Options.svelte';
  import Packages from './Packages.svelte';

  let input: HTMLInputElement;
  const M = $derived(viewer.M), mac = /Mac|iP/.test(navigator.platform);
  const calls = $derived(M ? M.T.nodes.filter((_, i) => viewer.setup || !M.setup[i]).length : 0);
  const check = $derived.by(() => {
    if (!M) return null; const c = M.T.check, bad = c.mismatches?.length || 0, out = c.outside || [];
    return {
      bad, short: bad ? `${bad} ${bad === 1 ? 'count differs' : 'counts differ'}` : 'Complete',
      name: bad ? `${bad} of ${c.blocks} counts differ from Go's coverage` : out.length ? 'Recording of this call is complete' : 'Recording is complete',
      tip: bad ? `${bad} of ${c.blocks} code blocks don't match Go's own coverage counts:` : out.length ? `Every code block this call reached matches Go's own coverage counts. ${out.length} elsewhere don't:` : `All ${c.blocks} code blocks match Go's own coverage counts`,
      list: (bad ? c.mismatches : out).slice(0, 5),
    };
  });
  const views = $derived<{ id: View; name: string; go: () => void }[]>([
    ...(M?.notes.story.length ? [{ id: 'story' as const, name: 'Story', go: () => viewer.toStep(viewer.step) }] : []),
    { id: 'read', name: 'Read', go: () => viewer.toRead() }, { id: 'calls', name: viewer.small ? 'Calls' : 'Call tree', go: () => viewer.toCalls() },
  ]);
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
  <input bind:this={input} type="file" accept=".json" class="hidden" aria-label="Open trace" onchange={() => { const f = input.files?.[0]; if (f) viewer.read(f); input.value = ''; }} />
  {#if M && check}
    <div class="flex min-w-0 flex-1 items-center gap-3">
      <h1 class="min-w-0 truncate text-[15px] font-semibold tracking-tight" title={M.T.title}>{M.T.title}</h1>
      {#if viewer.w >= 900}<span class="shrink-0 text-[13px] text-mut tabular-nums">{calls} {calls === 1 ? 'call' : 'calls'}</span>{/if}
      <Tooltip.Provider delayDuration={150}>
        <Tooltip.Root disableCloseOnTriggerClick>
          <Tooltip.Trigger class="flex h-6 shrink-0 items-center gap-1.5 rounded-full px-1.5 text-xs font-medium {viewer.w >= 1200 ? 'pr-2.5 pl-2' : ''} {check.bad ? 'bg-bad/10 text-bad' : 'bg-ink/6 text-mut'}" aria-label={check.name}>
            {#if check.bad}<TriangleAlert size={13} />{:else}<Check size={13} strokeWidth={2.5} />{/if}{#if viewer.w >= 1200}{check.short}{/if}
          </Tooltip.Trigger>
          <Tooltip.Portal>
            <Tooltip.Content side="bottom" align="start" sideOffset={8} collisionPadding={8} class="pop z-50 max-w-md rounded-lg border bg-bg px-3.5 py-2.5 text-[13px] leading-relaxed shadow-pop">
              <p class="font-semibold {check.bad ? 'text-bad' : ''}">{check.name}</p><p class="text-mut">{check.tip}</p>
              {#if check.list.length}<ul class="mt-1 font-mono text-xs leading-5">{#each check.list as x}<li class="wrap-anywhere">{x}</li>{/each}</ul>{/if}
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
      <Options onopen={() => input.click()} />
    </div>
  {:else}
    <h1 class="flex-1 text-[15px] font-semibold">codetrace</h1>
    <button class="flex h-8 items-center gap-2 rounded-md bg-accent px-3 font-medium text-accent-ink hover:opacity-90" onclick={() => input.click()}><FolderOpen size={15} />Open trace</button>
  {/if}
</header>
{#if M && hits && viewer.small}<div class="shrink-0 border-b bg-surface py-1 pr-1.5 pl-3">{@render matches()}</div>{/if}
