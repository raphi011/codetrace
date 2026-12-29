<script lang="ts">
  import ArrowLeft from '@lucide/svelte/icons/arrow-left';
  import Check from '@lucide/svelte/icons/check';
  import ChevronDown from '@lucide/svelte/icons/chevron-down';
  import ChevronRight from '@lucide/svelte/icons/chevron-right';
  import ChevronUp from '@lucide/svelte/icons/chevron-up';
  import Copy from '@lucide/svelte/icons/copy';
  import MessageSquarePlus from '@lucide/svelte/icons/message-square-plus';
  import { chat } from '../lib/chat.svelte';
  import * as from from '../lib/context';
  import { nav } from '../lib/history.svelte';
  import { viewer } from '../lib/viewer.svelte';

  import Enlarge from './Enlarge.svelte';
  import OpenIn from './OpenIn.svelte';

  // The call stack around what is being read, and what can be done with the current call.
  const M = $derived(viewer.M!);
  // As many callers as fit, by the room there really is. The current name always shows.
  let bar = $state(0), room = $state(0);
  const crumbs = $derived.by(() => {
    const c = viewer.chain; let k = c.length - 1, left = room - name(c[k]).length * 7.8 - 8;
    while (k > 0 && !viewer.small && left - (name(c[k - 1]).length * 7.8 + 25) > (k > 1 ? 33 : 0)) left -= name(c[--k]).length * 7.8 + 25;
    return c.slice(k);
  });
  const above = $derived(viewer.chain.slice(0, viewer.chain.length - crumbs.length));
  const name = (i: number) => (viewer.small ? M.bare(i).replace(/^\w+\./, '') : M.label(i));
  const button = 'flex h-7 shrink-0 items-center gap-1.5 rounded-md px-2.5 text-[13px] font-medium whitespace-nowrap transition-colors hover:bg-raised';
</script>

<div bind:clientWidth={bar} class="flex h-10 shrink-0 items-center gap-1 border-b bg-bg pr-1.5 pl-3">
  {#if nav.at > 0}<button class="{button} -ml-1.5 px-1.5! text-mut hover:text-ink" title="Back to where you were (b)" aria-label="Back to where you were" onclick={() => nav.back()}><ArrowLeft size={15} /></button>{/if}
  <div aria-label="Current call stack" role="group" bind:clientWidth={room} class="flex min-w-0 flex-1 items-center overflow-hidden font-mono text-[13px] whitespace-nowrap">
    {#if above.length}
      <button class="shrink-0 rounded px-1 text-mut hover:bg-raised hover:text-ink" title={above.map((i) => M.label(i)).join(' › ')} aria-label="The caller, {M.label(above[above.length - 1])}" onclick={() => viewer.go(above[above.length - 1])}>…</button>
      <ChevronRight size={13} class="mx-0.5 shrink-0 text-mut" aria-hidden="true" />
    {/if}
    {#each crumbs as i, x (i)}
      {const on = $derived(x === crumbs.length - 1)}
      <button class="truncate rounded px-1 py-0.5 hover:bg-raised {on ? 'min-w-0 font-semibold text-ink' : 'shrink-0 text-mut hover:text-ink'}" title={M.label(i)} aria-current={on ? 'location' : undefined} onclick={() => viewer.go(i)}>{name(i)}</button>
      {#if !on}<ChevronRight size={13} class="mx-0.5 shrink-0 text-mut" aria-hidden="true" />{/if}
    {/each}
  </div>
  {#if viewer.detour}<button class="{button} bg-accent text-accent-ink hover:bg-accent/85" aria-label="Back to story" onclick={() => viewer.toStory()}>{bar < 560 ? 'Story' : 'Back to story'}</button>{/if}
  <button class="{button} {viewer.valsOn ? 'bg-raised' : 'text-mut hover:text-ink'}" aria-pressed={viewer.valsOn} title="Show what the current call was given and returned (v)" onclick={() => viewer.flipVals()}>Values</button>
  {#if chat.on}
    <button class="{button} text-mut hover:text-ink" title="Ask about this call (c)" aria-label="Ask about this call" onclick={() => chat.add(from.call(viewer.act))}><MessageSquarePlus size={14} aria-hidden="true" />{bar < 560 ? '' : 'Ask'}</button>
  {:else if !viewer.small}
    <button class="{button} text-mut hover:text-ink" title="Copies a prompt for any coding agent: which call this is and how to look it up. Add your question" aria-label={viewer.copied === 'ask' ? 'Copied' : 'Copy as prompt'} onclick={() => viewer.ask()}>
      {#if viewer.copied === 'ask'}<Check size={14} class="text-accent" />{bar < 760 ? '' : 'Copied'}{:else}<Copy size={14} />{bar < 760 ? '' : 'Copy as prompt'}{/if}
    </button>
  {/if}
  {#if bar >= 480}<OpenIn file={M.fn(viewer.act).file} line={typeof viewer.jumped === 'number' ? viewer.jumped : M.fn(viewer.act).line} short={bar < 760} />{/if}
  <span class="mx-0.5 h-4 w-px shrink-0 bg-line" aria-hidden="true"></span>
  <button class="{button} px-1.5! text-mut hover:text-ink" title="Previous call (k)" aria-label="Previous call" onclick={() => viewer.move(-1)}><ChevronUp size={16} /></button>
  <button class="{button} px-1.5! text-mut hover:text-ink" title="Next call (j)" aria-label="Next call" onclick={() => viewer.move(1)}><ChevronDown size={16} /></button>
  <Enlarge />
</div>
