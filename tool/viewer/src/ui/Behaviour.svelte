<script lang="ts">
  import { ArrowLeft, Library, Map, TriangleAlert } from '@lucide/svelte';
  import { behaviour, count, page, place, range, reach, often, says, unseen, type Contact, type Place } from '../lib/behaviour';
  import { licences } from '../lib/licences.svelte';
  import Functions from './Functions.svelte';
  import Seen from './Seen.svelte';
  import Themes from './Themes.svelte';

  // What one function did in all recordings: seen, not promised.
  const P = behaviour!, b = P.fn, begun = b ? unseen(b) : [], MOST = 12;
  let allTests = $state(false);
  const missing = $derived(allTests ? b?.missing ?? [] : (b?.missing ?? []).slice(0, 5));
  const h2 = 'text-[17px] font-semibold tracking-[-0.005em]', text = 'text-[13px] leading-relaxed text-mut';
</script>

{#snippet places(title: string, about: string, l: Place[])}
  {#if l.length}
    <section class="mt-10">
      <h2 class={h2}>{title}</h2>
      <p class="mt-1 max-w-[70ch] {text}">{about}</p>
      <ul class="mt-3 border-t">
        {#each l as p}<li class="flex flex-wrap items-baseline gap-x-4 gap-y-0.5 border-b py-1.5"><span class="w-24 shrink-0 text-[13px] text-mut tabular-nums">{p.part ? 'Part of ' : ''}{p.to > p.from ? 'Lines' : p.part ? 'line' : 'Line'} {range(p)}</span><code class="min-w-0 flex-1 basis-52 truncate font-mono text-[13px]">{p.text}</code>{#if p.why}<span class="w-full text-[13px] text-mut sm:pl-28">{p.why}</span>{/if}</li>{/each}
      </ul>
    </section>
  {/if}
{/snippet}

{#snippet contacts(title: string, none: string, l: Contact[])}
  <section class="min-w-0">
    <h2 class={h2}>{title}</h2>
    <ul class="mt-3 border-t">
      {#each l.slice(0, 40) as c}
        {const at = $derived(place(b!, c.at))}
        <li class="border-b py-2">
          <p class="wrap-anywhere">{#if !c.name}<span>Code that isn't recorded, such as the test or a library</span>{:else if page(c.key)}<a class="font-mono text-[13px] font-medium text-accent hover:underline" href={page(c.key)}>{c.name}</a>{:else}<span class="font-mono text-[13px] font-medium">{c.name}</span>{/if}</p>
          <p class={text}>{c.line ? `Line ${c.line}, ` : ''}{count(c.calls, 'call')}{c.counted ? (c.counted === c.calls ? ', only counted' : `, ${c.counted.toLocaleString('en')} of them only counted`) : ''}{c.via ? `, through ${c.via}` : ''}{c.go ? ', started, not called' : ''}{c.old ? ', before a change' : ''}{#if at}. <a class="text-accent hover:underline" href={at}>{c.counted === c.calls ? 'See where' : 'See one'}</a>{/if}</p>
        </li>
      {:else}<li class="border-b py-2 {text}">{none}</li>{/each}
      {#if l.length > 40}<li class="py-2 {text}">And {l.length - 40} more.</li>{/if}
    </ul>
  </section>
{/snippet}

<div class="min-h-0 flex-1 overflow-y-auto">
  <main class="mx-auto max-w-[1280px] px-4 pt-6 pb-24 sm:px-8 sm:pt-8">
    <header class="flex items-start gap-4">
      <div class="min-w-0 flex-1">
        {#if P.served}<nav class="mb-3 flex flex-wrap gap-x-5 gap-y-1 text-[13px]"><a class="flex items-center gap-1.5 text-mut hover:text-ink" href="../../"><Library size={14} aria-hidden="true" />Start page</a>{#if P.map}<a class="flex items-center gap-1.5 text-mut hover:text-ink" href={P.map + (b ? '#' + new URLSearchParams({ key: b.key }) : '')}><Map size={14} aria-hidden="true" />{b ? 'On the map' : 'Map'} of {P.project}</a>{/if}{#if b}<a class="flex items-center gap-1.5 text-mut hover:text-ink" href="./"><ArrowLeft size={14} aria-hidden="true" />All functions</a>{/if}</nav>{/if}
        {#if b}
          <h1 class="font-mono text-[22px] leading-tight font-semibold wrap-anywhere sm:text-[26px]">{b.name}</h1>
          <p class="mt-1.5 font-mono text-xs text-mut wrap-anywhere">{b.file}:{b.line}–{b.end}{#if b.of}<span class="font-sans">, inside of {b.of}</span>{/if}</p>
        {:else}<h1 class="text-[28px] leading-tight font-semibold tracking-[-0.015em]">Functions{P.project ? ' of ' + P.project : ''}</h1>{/if}
      </div>
      <Themes />
    </header>
    {#if P.note}<p role="alert" class="mt-6 flex gap-2.5 rounded-lg border px-3.5 py-2.5 wrap-anywhere"><TriangleAlert size={16} class="mt-0.5 shrink-0 text-warn" aria-hidden="true" />{P.note}</p>{/if}

    {#if b}
      <div class="mt-5 max-w-[75ch] leading-relaxed">
        <p>{#if b.now}<strong class="font-semibold">Seen, not promised:</strong> {often(b.now)}{:else}<strong class="font-semibold">No recording has a call of it as it is now.</strong>{/if} {reach(b)}</p>
        {#each b.notes ?? [] as n}<p class="mt-1.5 {text}">{n}</p>{/each}
      </div>

      <Seen {b} o={b.now} />

      {@render places('Never ran', 'No test runs these lines, and all tests are known and up to date.' + (b.why ? ` But ${b.why}.` : ''), b.never)}
      {@render places('Unknown', 'Nobody can tell whether a test runs these lines.', b.unknown)}
      {@render places('Run by a test, but not seen', 'A test begins the code with these lines, by the coverage, but no recorded call ran them.', begun)}

      {#if b.callers.length || b.callees.length}
        <div class="mt-10 grid gap-x-10 gap-y-10 md:grid-cols-2">
          {@render contacts('Called by', 'No recording tells who called it.', b.callers)}
          {@render contacts('It called', 'No recording has a call that it made to code of this project.', b.callees)}
        </div>
      {/if}

      {#if b.missing?.length}
        <section class="mt-10">
          <h2 class={h2}>Tests without a recording</h2>
          <p class="mt-1 max-w-[70ch] {text}">They reach the function, and what it does there now nobody has seen.{b.now?.unnamed ? ' Some recordings are of a test that isn’t known, which can be one of these.' : ''} To record one, then reload this page{P.served ? '' : ' after writing it again'}:</p>
          <ul class="mt-3 border-t">
            {#each missing as m}<li class="border-b py-2.5"><p class="wrap-anywhere">{m.test}{#if m.why}<span class="text-[13px] text-mut">, {m.why}</span>{/if}</p><code class="mt-1.5 block rounded-md bg-surface px-2.5 py-1.5 font-mono text-xs leading-relaxed wrap-anywhere select-all">{m.do}</code></li>{/each}
          </ul>
          {#if b.missing.length > missing.length}<button class="mt-2 rounded-md px-2 py-1 text-[13px] text-accent hover:bg-surface" onclick={() => (allTests = true)}>{b.missing.length - missing.length} more</button>{/if}
        </section>
      {/if}
      {#if b.maybe?.length}<p class="mt-6 {text} wrap-anywhere">Nobody can tell whether these reach it: {b.maybe.slice(0, MOST).join(', ')}{b.maybe.length > MOST ? ` and ${b.maybe.length - MOST} more` : ''}</p>{/if}

      {#if b.older?.length}
        <section class="mt-12">
          <h2 class={h2}>Before a change</h2>
          <p class="mt-1 max-w-[70ch] {text}">These calls are of older code. They say nothing about the function as it is now.</p>
          <div class="mt-3 border-t">
            {#each b.older as o}
              <details class="group border-b">
                <summary class="cursor-pointer rounded-md py-3 hover:bg-surface"><span class="font-medium">{o.why![0].toUpperCase() + o.why!.slice(1)}</span><span class="ml-2 {text}">{often(o)}</span></summary>
                <div class="pb-8"><Seen {b} {o} old /></div>
              </details>
            {/each}
          </div>
        </section>
      {/if}

      {#if b.recordings?.length}
        <section class="mt-12">
          <h2 class={h2}>Recordings</h2>
          <ul class="mt-3 border-t">
            {#each b.recordings as r}<li class="border-b py-2 wrap-anywhere">{#if r.href}<a class="text-accent hover:underline" href={r.href}>{r.test || r.title}</a>{:else}{r.test || r.title}{/if}<span class="block {text}">{says(r)}{r.test ? '' : ', of a test that the index can’t tell'}</span></li>{/each}
          </ul>
        </section>
      {/if}
    {:else if P.fns}<Functions all={P.fns} />{/if}
    <button class="mt-12 text-xs text-mut hover:text-ink" onclick={() => licences.show()}>Licences</button>
  </main>
</div>
