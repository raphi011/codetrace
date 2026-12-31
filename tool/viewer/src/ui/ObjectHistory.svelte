<script lang="ts">
  import { nav } from '../lib/history.svelte';
  import { changes, doubt, less, missing, moments, named, objectOf, pair, target, tells, times, where } from '../lib/objects';
  import type { Place, Thing } from '../lib/types';
  import { tidy } from '../lib/values';
  import { viewer } from '../lib/viewer.svelte';
  import Bits from './Bits.svelte';
  import Value from './Value.svelte';

  // One object through the run, or the list to pick it from.
  let { id }: { id?: number } = $props();
  const STEP = 50, M = $derived(viewer.M!), all = $derived(M.T.objects), o = $derived(objectOf(M, id));
  let text = $state(''), still = $state(false), most = $state(STEP), parts = $state(false);

  const first = (x: Thing) => tidy(x.entries.find((e) => e.new && !e.field)?.new || '');
  const found = $derived.by(() => { const q = text.trim().toLowerCase(); return (all?.list || []).filter((x) => !q || (named(x) + ' ' + first(x)).toLowerCase().includes(q)); });
  const moved = $derived(found.filter((x) => x.entries.some(tells))), list = $derived(still ? found : moved);

  const told = $derived(o ? moments(M, o) : []), inside = $derived(told.filter((m) => m.at.kind === 'inside').length), shown = $derived(parts ? told : told.filter((m) => m.at.kind !== 'inside'));
  $effect(() => { void id; most = STEP; });

  const visit = (p: Place) => nav.visit(() => { if (viewer.small) viewer.panels = []; void viewer.go(...target(p)); });
  const more = 'rounded-md px-2 py-1.5 text-[13px] font-medium text-mut hover:bg-surface hover:text-ink pointer-coarse:py-2.5';
</script>

{#snippet place(p: Place)}<button class="font-medium text-accent wrap-anywhere hover:underline" title="Show it in Read" onclick={() => visit(p)}>{where(M, p)}</button>{#if p.name}<span class="text-mut">, as <span class="font-mono text-xs wrap-anywhere">{p.name}</span></span>{/if}{/snippet}

{#if !all}
  <p class="px-4 py-3.5 leading-relaxed text-mut">This recording doesn't tell objects apart, so nobody can follow one through it. Its language can't do it, or it was made by an older codetrace. Then record it again.</p>
{:else if o}
  <p class="border-b px-4 py-3 text-[13px] leading-normal text-mut">Seen {times(o.seen, 'time')}, with {times(changes(o), 'change')}. It is only seen where a call begins or ends and where a line sets a variable. Only a line that is named here is known to have set it, and the value before is the one that was seen last.</p>
  <ol class="px-4 py-3.5">
    {#each shown.slice(0, most) as m, k (k)}
      {const e = $derived(m.at)}
      <li class="relative border-l pb-4 pl-4 last:pb-0 {e.call === viewer.act ? 'border-accent' : ''}">
        <span class="absolute top-[5px] -left-[5px] size-[9px] rounded-full border-2 border-bg {e.kind === 'set' ? 'bg-accent' : e.kind === 'changed' ? 'bg-warn' : 'bg-mut'}" aria-hidden="true"></span>
        {#if e.kind === 'changed'}
          <div class="text-[13px] leading-normal"><span class="font-medium">{m.head}</span> between {@render place(e.from!)} and {@render place(e)}</div>
        {:else}
          <button class="text-[13px] leading-normal font-medium wrap-anywhere hover:text-accent hover:underline" title="Show it in Read" aria-current={e.call === viewer.act ? 'location' : undefined} onclick={() => visit(e)}>{m.head}</button>{#if m.as}<span class="text-[13px] text-mut">, as <span class="font-mono text-xs wrap-anywhere">{m.as}</span></span>{/if}
        {/if}
        {#each m.fields as f}
          {const v = $derived(pair(f))}
          <div class="mt-1 font-mono text-[13px] leading-[1.6] wrap-anywhere"><span class="font-semibold">{f.field}</span> {#if f.kind === 'set'}<span class="font-sans text-mut">set to</span>{' '}{:else if f.from}<del class="text-mut decoration-mut">{v.old}</del> <span class="text-mut" aria-hidden="true">→</span>{' '}{/if}<ins class="no-underline"><Bits text={v.now} /></ins>{#if f.kind === 'set' && f.from}<span class="font-sans text-mut">, last seen as</span>{' '}<span class="text-mut">{v.old}</span>{/if}</div>
        {/each}
        {#if e.kind === 'set' && e.from}<p class="mt-0.5 text-xs leading-normal text-mut">It was seen last at {@render place(e.from)}</p>{/if}
        {#each m.notes as n}<p class="mt-0.5 text-xs leading-normal text-warn">{n}</p>{/each}
        {#if e.new && !e.field}<div class="mt-1"><Value value={e.new} label={named(o)} call={e.call} id="object{k}" /></div>{/if}
      </li>
    {/each}
  </ol>
  <div class="flex flex-col items-start px-2 pb-3">
    {#if shown.length > most}<button class={more} onclick={() => (most += 5 * STEP)}>{shown.length - most} more</button>{/if}
    {#if inside}<button class={more} aria-pressed={parts} onclick={() => (parts = !parts)}>{parts ? 'Hide' : 'Show'} {o.more ? `${inside} of ${inside + o.more} places` : times(inside, 'place')} where it was only a part of what was passed</button>{/if}
  </div>
  {#if less(o)}<p class="px-4 pb-3 text-xs leading-normal text-mut">{less(o)}</p>{/if}
  {#if o.blind?.length}<p class="border-t px-4 py-3 text-xs leading-normal text-warn">Changes can be missing, because these are cut, redacted or look like others, as functions, channels and two of the same name do: <span class="font-mono wrap-anywhere">{o.blind.join(', ')}</span></p>{/if}
{:else}
  <div class="border-b px-4 py-3">
    <p class="text-[13px] leading-normal text-mut">Pick an object to see what happened to it, in order.</p>
    <input bind:value={text} type="text" placeholder="Filter by type or value" aria-label="Filter the objects" class="mt-2.5 h-8 w-full rounded-md border bg-surface px-2.5 text-[13px] outline-none placeholder:text-mut focus:border-accent" />
  </div>
  <div class="p-2">
    {#each list.slice(0, most) as x (x.id)}
      <button class="block w-full rounded-md px-2 py-1.5 hover:bg-surface" onclick={() => viewer.show({ objects: true, object: x.id })}>
        <span class="flex items-baseline gap-3"><span class="min-w-0 flex-1 font-mono text-[13px] font-medium wrap-anywhere">{named(x)}</span><span class="shrink-0 text-xs text-mut tabular-nums">{times(changes(x), 'change')}</span></span>
        {#if first(x)}<span class="block truncate font-mono text-xs text-mut">{first(x)}</span>{/if}
        {#if less(x)}<span class="block text-xs text-mut">{less(x)}</span>{/if}
        {#if doubt(x)}<span class="block truncate text-xs text-mut">{doubt(x)}</span>{/if}
      </button>
    {:else}<p class="px-2 py-1.5 text-[13px] text-mut">{found.length ? 'None of them was seen to change.' : text.trim() ? 'No object matches.' : 'No object was seen.'}</p>{/each}
    {#if list.length > most}<button class={more} onclick={() => (most += 5 * STEP)}>{list.length - most} more</button>{/if}
    {#if found.length > moved.length}<button class={more} aria-pressed={still} onclick={() => (still = !still)}>{still ? 'Hide' : 'Show'} {times(found.length - moved.length, 'object')} without a change that was seen</button>{/if}
  </div>
  {#each missing(all) as m}<p class="px-4 pb-3 text-xs leading-normal text-mut">{m}</p>{/each}
{/if}
